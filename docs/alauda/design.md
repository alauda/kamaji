# Kamaji 26.12.3-edge Alauda 改造设计

## 1. 结论

本仓库以上游 tag `26.12.3-edge`（`43caf862`）为基线，在分支 `dev/26.12.3-edge` 上做五项改造，供重新提供的 Hosted Control Plane Cluster Provider 插件使用（需求来源：`cluster-api-control-plane-provider-kamaji` 仓库 `docs/acp-hcp-poc/deploy-k8s-1.36.md` 第 3.1、12 节）：

| # | 改造 | 对应需求 | 上游现状 |
|---|---|---|---|
| 1 | 控制面证书有效期可配置，ACP 固定 10 年 | 部署文档第 12.1 节第 3 项 | 叶证书和 kubeconfig 客户端证书固定为 kubeadm 默认 1 年 |
| 2 | 控制面 Pod 的 `terminationGracePeriodSeconds` 可配置 | K4 | 无该字段，使用默认 30 秒 |
| 3 | kube-apiserver liveness 探针路径可配置 | K5 | 固定为 `/livez`，包含 etcd 检查 |
| 4 | 控制面镜像拉取策略可配置 | K7 | kube-apiserver、kine、konnectivity-server 固定为 `Always` |
| 5 | kube-proxy 模式可按集群配置为 `iptables`、`ipvs` 或 `nftables` | 按集群选择 CNI/代理模式 | kube-proxy addon 只支持镜像仓库和 tag，模式固定为 kubeadm 默认的 `iptables` |

前四项通过 **Kamaji 管理器启动参数**提供，默认值保持上游行为，由插件 chart 设置 ACP 取值。第五项按集群区分，通过注解 `cpaas.io/kube-proxy-mode` 配置；Kamaji provider 已把 `KamajiControlPlane`（KCP）的注解透传到 TCP，不需要为此改 provider 代码。五项都不修改 `TenantControlPlane`（TCP）CRD。

## 2. 设计原则

- **配置入口放在 Kamaji 启动参数，不加 TCP 字段**：四项取值在一个 global 内对所有 HCP 集群相同，不需要按集群区分。加 TCP 字段需要同步升级 CRD，provider 也要基于新的 Kamaji API 重新构建；否则 provider 用旧结构体更新 TCP 时会丢弃新字段。
- **按集群区分的配置用 TCP 注解**：kube-proxy 模式随所选 CNI 不同，无法用全局参数；同样不加 TCP 字段，Kamaji 从 TCP 注解读取，KCP 上设置的注解由 provider 透传。
- **默认值等于上游行为**：不设置新参数时，生成的控制面 Deployment 与上游 `26.12.3-edge` 完全一致。
- **便于 rebase**：证书有效期、控制面 Deployment 三项各一个提交，改动集中在 kubeadm 配置生成和控制面 Deployment 构建两处，便于跟进后续上游版本。可在上游接受的项（如探针路径、拉取策略）后续尝试回馈社区。

## 3. 改造内容

### 3.1 控制面证书有效期

新增启动参数：

| 参数 | 默认值 | ACP 取值 |
|---|---|---|
| `--certificate-validity-period` | `0`，即 kubeadm 默认 1 年 | `87600h` |
| `--ca-certificate-validity-period` | `0`，即 kubeadm 默认 10 年 | `87600h` |

证书有效期必须大于 `--certificate-expiration-deadline`（否则每次调谐都会轮转），且不超过 CA 有效期，否则 Kamaji 启动失败。单独部署的 kubeconfig-generator 有自己的 `--certificate-expiration-deadline`，不做该校验，取值也须小于证书有效期。

行为：

- Kamaji 生成每个 TCP 的 kubeadm 配置时，把非零值写入 `ClusterConfiguration` 的 `certificateValidityPeriod`、`caCertificateValidityPeriod`。Kamaji 依赖的 kubeadm v1.37.3 已支持这两个字段。
- 覆盖范围：控制面 CA、front-proxy CA，以及 apiserver、apiserver-kubelet-client、front-proxy-client 证书；Kamaji 生成的 admin、controller-manager、scheduler 等 kubeconfig 客户端证书已经读取 `certificateValidityPeriod`，随之变为 10 年。
- `KubeconfigGenerator` 签发的 kubeconfig 原先直接使用 1 年常量，改为读取所属 TCP kubeadm 配置中的有效期。
- 不变的部分：`DataStore` etcd 客户端证书和 Konnectivity 证书已由 Kamaji 固定为 10 年；worker kubelet 证书由 kube-controller-manager 的 `--cluster-signing-duration` 控制，通过 `extraArgs` 配置，不属于本改造。

存量集群：设置参数后，每个 TCP 保存的 kubeadm 配置写入两个有效期字段；租户集群的 `kube-system/kubeadm-config` 在下一次同步（包括 Kamaji 重启后）时随之更新，worker 不从中读取证书有效期。Kamaji 的 kubeadm 配置校验和不包含有效期所在的 `ClusterConfiguration`，因此不会重签证书或 kubeconfig，也不会触发控制面滚动。已签发的 1 年证书和 kubeconfig 到达 `--certificate-expiration-deadline` 时轮转，此后签发的为 10 年。

叶证书的实际有效期不超过签发它的 CA：kubeadm 不按 CA 截断叶证书的到期时间，CA 过期后叶证书无法通过校验；Kamaji 在 CA 到期前轮转 CA 并重签全部证书。存量集群的 CA 剩余有效期不足 10 年，其叶证书的有效期实际以 CA 为准。

CA 轮转只在 TCP 调谐时检查，Kamaji 不按 CA 到期时间安排调谐。存量集群上 10 年叶证书的轮转时间晚于 CA 到期，CA 能否按时轮转取决于周期性调谐，因此 `--cache-resync-period`（默认 10 小时）必须小于 `--certificate-expiration-deadline`（默认 24 小时）。上游也依赖周期性调谐轮转 CA，本改造不改变该机制。

### 3.2 控制面 Pod 优雅退出时间

新增启动参数 `--control-plane-termination-grace-period`，默认 `30s`（与 Kubernetes 默认值一致），ACP 取值 `135s`。取值必须是非负整秒。

行为：

- Kamaji 始终在控制面 Deployment 的 Pod 模板上写入 `terminationGracePeriodSeconds`，去掉参数后恢复为 30 秒。
- 该时间覆盖控制面 Pod 内的全部容器。kube-apiserver 的 K3 参数（`--shutdown-delay-duration=70s` 等）仍通过 `extraArgs` 配置，在本项上线后启用。

影响：部署文档要求滚动参数 `maxSurge: 0`、`maxUnavailable: 1`，每个旧副本最长占用 135 秒才退出，3 副本滚动的最长时间相应增加。

### 3.3 kube-apiserver liveness 探针路径

新增启动参数 `--apiserver-liveness-probe-path`，默认 `/livez`，ACP 取值 `/livez?exclude=etcd`。取值必须以 `/` 开头。

行为：

- 只替换 kube-apiserver liveness 探针的路径；readiness（`/readyz`）和 startup（`/livez`）保持不变，startup 和 readiness 仍要求 etcd 可用。
- 探针的周期、超时、阈值仍由 TCP 现有的 `probes` 字段覆盖，两者互不影响。

目的：etcd 短暂抖动时，避免所有 kube-apiserver 副本同时因 liveness 失败被重启。

### 3.4 控制面镜像拉取策略

新增启动参数 `--control-plane-image-pull-policy`，默认 `Always`，可选 `Always`、`IfNotPresent`、`Never`，ACP 取值 `IfNotPresent`。

行为：

- 作用于上游写死为 `Always` 的 kube-apiserver、kine、konnectivity-server 容器。
- kube-controller-manager、kube-scheduler 上游不设置拉取策略，保持不变。
- 启动时校验取值，非法值直接报错退出。

目的：global 镜像仓库不可用时，控制面 Pod 重建不因拉取镜像失败而阻塞。

### 3.5 kube-proxy 模式

注解 `cpaas.io/kube-proxy-mode` 设置在 `KamajiControlPlane` 上（也可直接设置在 TCP 上），取值 `iptables`、`ipvs`、`nftables`；未设置或为空时固定为 `iptables`，与上游默认一致。`ntfs` 不是 kube-proxy 的模式名，按非法值报错。

行为：

- Kamaji 生成 kube-proxy 清单时读取 TCP 注解，校验后写入 kubeadm `ClusterConfiguration.ComponentConfigs` 中的 `KubeProxyConfiguration.Mode`，再生成 `kube-system/kube-proxy` ConfigMap。
- 模式只在创建集群时设置，部署后不可更改：
  - TCP 准入 webhook 在创建和更新时校验模式值及 kube-proxy 有效版本；更新时拒绝任何改变生效模式的注解变更（含删除注解回退 `iptables`）。未设置注解与显式设置 `iptables` 为同一模式，可互换。
  - 存量非法值或当前版本不支持的注解视为从未生效（生效模式为默认 `iptables`），只允许修正为 `iptables` 或移除注解，不允许借修复改成 `ipvs`/`nftables`。
  - kube-proxy addon 调谐时也做同样的模式和有效版本校验，并始终按注解渲染 ConfigMap；租户侧手工修改 `kube-system/kube-proxy` 会在下一次调谐被覆盖回注解指定模式。
  - 通过 `KamajiControlPlane` 设置时，部署后修改 KCP 注解不会被 KCP API 拒绝（provider 没有对应的 KCP 准入校验），但 provider 同步到 TCP 时会被 TCP 准入 webhook 拒绝，导致同步持续失败，并可能阻塞该 KCP 触发的其他 TCP 更新。`cpaas.io/kube-proxy-mode` 只能在创建集群时设置，部署后不要修改；需要更换模式只能重新创建集群。
- `nftables` 要求 kube-proxy 有效版本 >= v1.31：`spec.addons.kubeProxy.imageTag` 非空时按该 tag，否则按 `spec.kubernetes.version`。上游 v1.29 为 alpha（需开启 feature gate）、v1.31 进入 beta（feature gate 默认开启，可不带额外开关使用 `nftables` 模式）、v1.33 GA；kube-proxy 默认模式在 v1.37 仍为 `iptables`。低版本在准入 webhook 和 addon 调谐时均报错并提示最低版本；`nftables` 下 `imageTag` 必须是可解析的版本号（如 `v1.31.0`、`v1.31.0-acp.1`），`latest` 等无法校验的 tag 会被拒绝。
- 非法值在准入 webhook 和 addon 调谐中都会报错，写明注解名和合法取值。
- 当前 provider 只新增/覆盖 KCP 注解，不会删除 KCP 上已移除的注解；存量集群删除 KCP 注解后仍保留原模式。

限制：

- `nftables` 需同时满足两项前置条件：kube-proxy 镜像内提供 `nft` 二进制且版本 >= 1.0.1（上游 v1.37.3 启动时校验）；worker 节点内核 >= 5.13（上游以此间接确认节点侧 nft 兼容）。设置非空 `KUBE_PROXY_NFTABLES_SKIP_KERNEL_VERSION_CHECK` 可跳过节点内核版本检查，但不代表节点侧 nft 兼容，仍需自行确认。ACP 4.5 的 kube-proxy 镜像不带 `nft`，使用 `nftables` 前需更换镜像并确认 worker 节点满足要求。
- Kamaji 只能校验模式值和 kube-proxy 版本，无法从管理集群检查 worker 节点的内核支持（`ip_vs`/ipset、nft）或 kube-proxy 镜像内是否带 `nft`；节点或镜像不支持时 kube-proxy Pod 会启动失败。`ipvs` 自 Kubernetes 1.35 起 deprecated，1.40 默认禁用、1.43 移除。
- 不可变保证由 TCP 准入 webhook 承担；删除或停用 webhook 需管理集群管理员权限，不属于保证范围。租户集群管理员直接修改租户内 kube-proxy ConfigMap 会被调谐覆盖，但其直接修改 DaemonSet/Pod 不属于管理面保证范围。

## 4. 升级影响

- 插件升级到本版本并设置上述参数后，Kamaji 会为每个存量 TCP 重新生成控制面 Deployment，§3.2 至 §3.4 会改变 Pod 模板，所有 HCP 控制面滚动一次。需在维护窗口内升级插件。
- §3.1 不触发滚动，存量证书和 kubeconfig 按 §3.1 所述在轮转时更新。
- 在本版本上去掉参数后恢复默认值，触发一次控制面滚动。
- `cpaas.io/kube-proxy-mode` 只在创建集群时生效，部署后不要修改：直接修改 KCP 注解虽会通过 KCP API，但 provider 更新 TCP 时会被 TCP 准入 webhook 拒绝，持续同步失败并可能阻塞该 KCP 的其他 TCP 更新；不触发控制面滚动。租户内手工改 kube-proxy ConfigMap 会被调谐覆盖回创建时模式；不设置注解的存量集群保持 `iptables`。
- 回退到上游镜像时，探针路径和拉取策略恢复上游默认；上游不写 `terminationGracePeriodSeconds`，存量 Deployment 保留 135 秒，需要手动改回。
- 两种回退方式下，已签发的 10 年证书都继续有效。

## 5. 验证

| 改造 | 验证方式 |
|---|---|
| §3.1 | 新建 HCP 集群，用 `openssl x509 -enddate` 检查控制面证书和 kubeconfig 客户端证书的 `notAfter` 为签发后 10 年 |
| §3.2 | 检查控制面 Deployment 的 `terminationGracePeriodSeconds` 为 135；启用 K3 参数后滚动控制面，观察客户端请求失败和 Pod 退出时间 |
| §3.3 | 检查 kube-apiserver liveness 探针路径；停掉一个 etcd 成员或注入网络延迟，确认 kube-apiserver 不因 liveness 失败重启 |
| §3.4 | 检查三类容器的 `imagePullPolicy`；镜像已在节点上时断开镜像仓库，删除控制面 Pod 后能正常重建 |
| §3.5 | 单测覆盖默认值、`iptables`、`ipvs`、`nftables`、非法值、`nftables` 版本下限（含 `imageTag` 覆盖）、部署后 webhook 拒绝模式变更和存量非法注解修复；新建集群后检查 `kube-system/kube-proxy` ConfigMap 的 `mode` 和 kube-proxy Pod 日志（`Using ipvs Proxier` 等） |
| 全部 | 单元测试覆盖默认值下三个定制字段与上游一致；整份 Deployment 与上游的比对在部署验证中进行 |

## 6. 不在本仓库处理的需求

以下需求在部署文档中列出，但改动不在 Kamaji：

- 控制面独立命名空间、CoreDNS 交接、K6 探针下发缺陷：Kamaji provider（部署文档第 3.1 节）。Kamaji 本身已在 TCP 所在命名空间创建控制面对象，无需修改。
- K1、K2、K9、K10、K14、M1、M2、M5 等启动参数：通过 `KamajiControlPlane` 的 `extraArgs` 配置，无需改代码。
- chart 设置本文新增的启动参数、镜像和 CRD 更新：插件 chart（`ait/chart-cluster-api-control-plane-provider-kamaji`）。

## 7. 待确认

- 代码迁移到 `code.alauda.io` 后的仓库位置，以及插件镜像 tag 规则（如 `26.12.3-edge-alauda.<n>`）。
- K4 取值 135 秒是否与 MetalLB 摘除时间匹配，K3 的 delay 最终取值（部署文档第 12.2 节）。
