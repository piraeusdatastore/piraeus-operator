package controller

import (
	"context"
	"testing"

	certmanagerv1 "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	cmmetav1 "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	piraeusiov1 "github.com/piraeusdatastore/piraeus-operator/v2/api/v1"
)

func TestDeleteInternalTLSCertificate(t *testing.T) {
	t.Parallel()

	const (
		namespace = "piraeus-datastore"
		nodeName  = "node1"
	)

	issuer := &cmmetav1.IssuerReference{Name: "linstor-internal-ca", Kind: "Issuer"}

	// certificate returns a Certificate, controlled by the satellite if sat is not nil.
	certificate := func(name string, sat *piraeusiov1.LinstorSatellite) *certmanagerv1.Certificate {
		cert := &certmanagerv1.Certificate{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Spec:       certmanagerv1.CertificateSpec{SecretName: nodeName + "-tls", IssuerRef: *issuer},
		}
		if sat != nil {
			cert.OwnerReferences = []metav1.OwnerReference{{
				APIVersion: piraeusiov1.GroupVersion.String(),
				Kind:       "LinstorSatellite",
				Name:       sat.Name,
				UID:        sat.UID,
				Controller: ptr.To(true),
			}}
		}

		return cert
	}

	secret := func(ns, name, certName string) *corev1.Secret {
		s := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}
		if certName != "" {
			s.Annotations = map[string]string{certmanagerv1.CertificateNameKey: certName}
		}

		return s
	}

	// Secrets that must survive in every test case.
	unrelatedSecrets := []client.Object{
		// User-provided secret without cert-manager annotation.
		secret(namespace, "user-provided", ""),
		// Issued for another satellite.
		secret(namespace, "node2-tls", "linstor-satellite.node2"),
		// Issued for a Certificate with the same name, but outside the operator namespace.
		secret("other", nodeName+"-tls", "linstor-satellite."+nodeName),
	}
	unrelatedNames := []string{"user-provided", "node2-tls", "other/" + nodeName + "-tls"}

	testcases := []struct {
		name             string
		spec             piraeusiov1.LinstorSatelliteSpec
		certName         string
		certIsControlled bool
		secrets          []client.Object
		expectedSecrets  []string
	}{
		{
			name:             "cert-manager with default secret name",
			spec:             piraeusiov1.LinstorSatelliteSpec{InternalTLS: &piraeusiov1.TLSConfigWithHandshakeDaemon{TLSConfig: piraeusiov1.TLSConfig{CertManager: issuer}}},
			certName:         "linstor-satellite." + nodeName,
			certIsControlled: true,
			secrets:          []client.Object{secret(namespace, nodeName+"-tls", "linstor-satellite."+nodeName)},
		},
		{
			name: "cert-manager with custom secret name and name separator",
			spec: piraeusiov1.LinstorSatelliteSpec{
				ResourceNameSuffixSeparator: "-",
				InternalTLS:                 &piraeusiov1.TLSConfigWithHandshakeDaemon{TLSConfig: piraeusiov1.TLSConfig{SecretName: "custom-tls", CertManager: issuer}},
			},
			certName:         "linstor-satellite-" + nodeName,
			certIsControlled: true,
			secrets:          []client.Object{secret(namespace, "custom-tls", "linstor-satellite-"+nodeName)},
		},
		{
			name:             "cert-manager with Certificate not controlled by satellite",
			spec:             piraeusiov1.LinstorSatelliteSpec{InternalTLS: &piraeusiov1.TLSConfigWithHandshakeDaemon{TLSConfig: piraeusiov1.TLSConfig{CertManager: issuer}}},
			certName:         "linstor-satellite." + nodeName,
			certIsControlled: false,
			secrets:          []client.Object{secret(namespace, nodeName+"-tls", "linstor-satellite."+nodeName)},
			expectedSecrets:  []string{nodeName + "-tls"},
		},
		{
			name:             "Certificate not controlled by satellite, without cert-manager",
			certName:         "linstor-satellite." + nodeName,
			certIsControlled: false,
			secrets:          []client.Object{secret(namespace, "user-managed-tls", "linstor-satellite."+nodeName)},
			expectedSecrets:  []string{"user-managed-tls"},
		},
		{
			name:             "Certificate left over after switching from cert-manager",
			spec:             piraeusiov1.LinstorSatelliteSpec{InternalTLS: &piraeusiov1.TLSConfigWithHandshakeDaemon{TLSConfig: piraeusiov1.TLSConfig{SecretName: "mine"}}},
			certName:         "linstor-satellite." + nodeName,
			certIsControlled: true,
			secrets: []client.Object{
				secret(namespace, nodeName+"-tls", "linstor-satellite."+nodeName),
				secret(namespace, "mine", ""),
			},
			expectedSecrets: []string{"mine"},
		},
		{
			name:            "switched from cert-manager to the issued secret",
			spec:            piraeusiov1.LinstorSatelliteSpec{InternalTLS: &piraeusiov1.TLSConfigWithHandshakeDaemon{TLSConfig: piraeusiov1.TLSConfig{SecretName: nodeName + "-tls"}}},
			secrets:         []client.Object{secret(namespace, nodeName+"-tls", "linstor-satellite."+nodeName)},
			expectedSecrets: []string{nodeName + "-tls"},
		},
		{
			name: "switched from cert-manager to another secret",
			spec: piraeusiov1.LinstorSatelliteSpec{InternalTLS: &piraeusiov1.TLSConfigWithHandshakeDaemon{TLSConfig: piraeusiov1.TLSConfig{SecretName: "mine"}}},
			secrets: []client.Object{
				secret(namespace, nodeName+"-tls", "linstor-satellite."+nodeName),
				secret(namespace, "mine", ""),
			},
			expectedSecrets: []string{"mine"},
		},
		{
			name:    "internal TLS disabled",
			secrets: []client.Object{secret(namespace, nodeName+"-tls", "linstor-satellite."+nodeName)},
		},
	}

	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, certmanagerv1.AddToScheme(scheme))
	require.NoError(t, piraeusiov1.AddToScheme(scheme))

	for i := range testcases {
		tcase := &testcases[i]
		t.Run(tcase.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			sat := &piraeusiov1.LinstorSatellite{
				ObjectMeta: metav1.ObjectMeta{Name: nodeName, UID: "c0ffee"},
				Spec:       tcase.spec,
			}

			var initial []client.Object
			for _, o := range unrelatedSecrets {
				initial = append(initial, o.DeepCopyObject().(client.Object))
			}

			for _, o := range tcase.secrets {
				initial = append(initial, o.DeepCopyObject().(client.Object))
			}

			if tcase.certName != "" {
				var owner *piraeusiov1.LinstorSatellite
				if tcase.certIsControlled {
					owner = sat
				}

				initial = append(initial, certificate(tcase.certName, owner))
			}

			cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initial...).Build()
			r := &LinstorSatelliteReconciler{Client: cl, Scheme: scheme, Namespace: namespace}

			done, err := r.deleteInternalTLSCertificate(ctx, sat)
			require.NoError(t, err)

			if tcase.certName != "" {
				err = cl.Get(ctx, types.NamespacedName{Namespace: namespace, Name: tcase.certName}, &certmanagerv1.Certificate{})
				if tcase.certIsControlled {
					assert.True(t, k8serrors.IsNotFound(err), "expected Certificate to be deleted, got %v", err)
				} else {
					assert.NoError(t, err)
				}
			}

			if tcase.certIsControlled {
				// A Certificate was deleted, so the finalizer must stay for one more pass. Simulate cert-manager
				// writing the Secret again while the Certificate was being deleted: the next pass removes it.
				assert.False(t, done)

				err = cl.Create(ctx, secret(namespace, "reissued-tls", tcase.certName))
				require.NoError(t, err)

				done, err = r.deleteInternalTLSCertificate(ctx, sat)
				require.NoError(t, err)
			}

			assert.True(t, done)

			var secrets corev1.SecretList
			err = cl.List(ctx, &secrets)
			require.NoError(t, err)

			var actual []string
			for _, s := range secrets.Items {
				if s.Namespace == namespace {
					actual = append(actual, s.Name)
				} else {
					actual = append(actual, s.Namespace+"/"+s.Name)
				}
			}

			expected := append(append([]string{}, unrelatedNames...), tcase.expectedSecrets...)
			assert.ElementsMatch(t, expected, actual)
		})
	}
}
