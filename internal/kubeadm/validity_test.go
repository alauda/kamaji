// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package kubeadm

import (
	"crypto/x509"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"k8s.io/client-go/tools/clientcmd"
	kubeadmconstants "k8s.io/kubernetes/cmd/kubeadm/app/constants"
)

func TestCertificateValidityPeriods(t *testing.T) {
	const tenYears = 87600 * time.Hour
	// kubeadm backdates NotBefore, and the test takes some time.
	tolerance := (kubeadmconstants.CertificateBackdate + time.Minute).Seconds()

	testCases := []struct {
		name        string
		certificate time.Duration
		ca          time.Duration
		wantCert    time.Duration
		wantCA      time.Duration
	}{
		{
			name:     "kubeadm defaults",
			wantCert: kubeadmconstants.CertificateValidityPeriod,
			wantCA:   kubeadmconstants.CACertificateValidityPeriod,
		},
		{
			name:        "overridden",
			certificate: tenYears,
			ca:          tenYears,
			wantCert:    tenYears,
			wantCA:      tenYears,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			created, err := CreateKubeadmInitConfiguration(Parameters{
				TenantControlPlaneName:          "tenant",
				TenantControlPlaneNamespace:     "default",
				TenantControlPlaneAddress:       "192.0.2.1",
				TenantControlPlanePort:          6443,
				TenantControlPlaneEndpoint:      "192.0.2.1:6443",
				TenantControlPlaneClusterDomain: "cluster.local",
				TenantControlPlanePodCIDR:       []string{"10.244.0.0/16"},
				TenantControlPlaneServiceCIDR:   []string{"10.96.0.0/12"},
				TenantControlPlaneVersion:       "v1.36.1",
				ETCDs:                           []string{"http://etcd.default.svc:2379"},
			})
			require.NoError(t, err)

			created.SetCertificateValidityPeriods(tc.certificate, tc.ca)
			// The certificates are issued from the configuration stored in the ConfigMap.
			stored, err := GetKubeadmInitConfigurationMap(*created)
			require.NoError(t, err)

			config, err := GetKubeadmInitConfigurationFromMap(stored)
			require.NoError(t, err)
			require.Equal(t, tc.wantCert, config.CertificateValidityPeriod())

			config.InitConfiguration.CertificatesDir = filepath.Join(t.TempDir(), "pki")

			ca, err := GenerateCACertificatePrivateKeyPair(kubeadmconstants.CACertAndKeyBaseName, config)
			require.NoError(t, err)

			caCert := parseCertificate(t, ca.Certificate)
			require.InDelta(t, tc.wantCA.Seconds(), caCert.NotAfter.Sub(caCert.NotBefore).Seconds(), tolerance)

			for _, baseName := range []string{
				kubeadmconstants.APIServerCertAndKeyBaseName,
				kubeadmconstants.APIServerKubeletClientCertAndKeyBaseName,
			} {
				pair, err := GenerateCertificatePrivateKeyPair(baseName, config, *ca)
				require.NoError(t, err)

				crt := parseCertificate(t, pair.Certificate)
				require.InDelta(t, tc.wantCert.Seconds(), crt.NotAfter.Sub(crt.NotBefore).Seconds(), tolerance, baseName)
			}

			kubeconfig, err := CreateKubeconfig(kubeadmconstants.AdminKubeConfigFileName, *ca, config)
			require.NoError(t, err)

			client := kubeadmKubeconfigClientCertificate(t, kubeconfig)
			require.InDelta(t, tc.wantCert.Seconds(), time.Until(client.NotAfter).Seconds(), tolerance)
		})
	}
}

func kubeadmKubeconfigClientCertificate(t *testing.T, content []byte) *x509.Certificate {
	t.Helper()

	kc, err := clientcmd.Load(content)
	require.NoError(t, err)
	require.Len(t, kc.AuthInfos, 1)

	for _, authInfo := range kc.AuthInfos {
		return parseCertificate(t, authInfo.ClientCertificateData)
	}

	return nil
}
