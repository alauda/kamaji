# Kamaji 26.12.3-edge Alauda 改造设计

## 1. 结论

本仓库以上游 tag `26.12.3-edge`（`43caf862`）为基线，在分支 `dev/26.12.3-edge` 上做四项改造，供重新提供的 Hosted Control Plane Cluster Provider 插件使用（需求来源：`cluster-api-control-plane-provider-kamaji` 仓库 `docs/acp-hcp-poc/deploy-k8s-1.36.md` 第 3.1、12 节）：

| # | 改造 | 对应需求 | 上游现状 |
|---|---|---|---|
| 1 | 控制面证书有效期可配置，ACP 固定 10 年 | 部署文档第 12.1 节第 3 项 | 叶证书和 kubeconfig 客户端证书固定为 kubeadm 默认 1 年 |
| 2 | 控制面 Pod 的 `terminationGracePeriodSeconds` 可配置 | K4 | 无该字段，使用默认 30 秒 |
| 3 | kube-apiserver liveness 探针路径可配置 | K5 | 固定为 `/livez`，包含 etcd 检查 |
| 4 | 控制面镜像拉取策略可配置 | K7 | kube-apiserver、kine、konnectivity-server 固定为 `Always` |

四项都通过 **Kamaji 管理器启动参数**提供，默认值保持上游行为，由插件 chart 设置 ACP 取值。不修改 `TenantControlPlane`（TCP）CRD，Kamaji provider 不需要为此改动。

## 2. 设计原则

- **配置入口放在 Kamaji 启动参数，不加 TCP 字段**：四项取值在一个 global 内对所有 HCP 集群相同，不需要按集群区分。加 TCP 字段需要同步升级 CRD，provider 也要基于新的 Kamaji API 重新构建；否则 provider 用旧结构体更新 TCP 时会丢弃新字段。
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

## 4. 升级影响

- 插件升级到本版本并设置上述参数后，Kamaji 会为每个存量 TCP 重新生成控制面 Deployment，§3.2 至 §3.4 会改变 Pod 模板，所有 HCP 控制面滚动一次。需在维护窗口内升级插件。
- §3.1 不触发滚动，存量证书和 kubeconfig 按 §3.1 所述在轮转时更新。
- 在本版本上去掉参数后恢复默认值，触发一次控制面滚动。
- 回退到上游镜像时，探针路径和拉取策略恢复上游默认；上游不写 `terminationGracePeriodSeconds`，存量 Deployment 保留 135 秒，需要手动改回。
- 两种回退方式下，已签发的 10 年证书都继续有效。

## 5. 验证

| 改造 | 验证方式 |
|---|---|
| §3.1 | 新建 HCP 集群，用 `openssl x509 -enddate` 检查控制面证书和 kubeconfig 客户端证书的 `notAfter` 为签发后 10 年 |
| §3.2 | 检查控制面 Deployment 的 `terminationGracePeriodSeconds` 为 135；启用 K3 参数后滚动控制面，观察客户端请求失败和 Pod 退出时间 |
| §3.3 | 检查 kube-apiserver liveness 探针路径；停掉一个 etcd 成员或注入网络延迟，确认 kube-apiserver 不因 liveness 失败重启 |
| §3.4 | 检查三类容器的 `imagePullPolicy`；镜像已在节点上时断开镜像仓库，删除控制面 Pod 后能正常重建 |
| 全部 | 单元测试覆盖默认值下三个定制字段与上游一致；整份 Deployment 与上游的比对在部署验证中进行 |

## 6. 不在本仓库处理的需求

以下需求在部署文档中列出，但改动不在 Kamaji：

- 控制面独立命名空间、CoreDNS 交接、K6 探针下发缺陷：Kamaji provider（部署文档第 3.1 节）。Kamaji 本身已在 TCP 所在命名空间创建控制面对象，无需修改。
- K1、K2、K9、K10、K14、M1、M2、M5 等启动参数：通过 `KamajiControlPlane` 的 `extraArgs` 配置，无需改代码。
- chart 设置本文新增的启动参数、镜像和 CRD 更新：插件仓库 `code.alauda.io/acp/cluster-api-provider-hcp`。

## 7. 发布

代码保留在 GitHub `alauda/kamaji`，改造经 PR 合入 `dev/26.12.3-edge`。发布时在该分支上打附注 tag `<上游 tag>-alauda.<n>`（如 `26.12.3-edge-alauda.1`），与 `alauda/cluster-api` 等 fork 的 tag 风格一致；上游 tag 不带 `v`，这里也不带。插件流水线按流水线参数 `kamajiTag` 解析该 tag 对应的提交并构建镜像，镜像 tag 为 `<Kamaji tag>-<插件版本>`，OCI revision 标签记录提交 SHA。

## 8. 待确认

- K4 取值 135 秒是否与 MetalLB 摘除时间匹配，K3 的 delay 最终取值（部署文档第 12.2 节）。
