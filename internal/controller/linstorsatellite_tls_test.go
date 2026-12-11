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

func TestInternalTLSSecretOwner(t *testing.T) {
	t.Parallel()

	const (
		namespace  = "piraeus-datastore"
		nodeName   = "node1"
		certName   = "linstor-satellite." + nodeName
		secretName = nodeName + "-tls"
	)

	issuer := &cmmetav1.IssuerReference{Name: "linstor-internal-ca", Kind: "Issuer"}
	certManagerSpec := piraeusiov1.LinstorSatelliteSpec{
		InternalTLS: &piraeusiov1.TLSConfigWithHandshakeDaemon{TLSConfig: piraeusiov1.TLSConfig{CertManager: issuer}},
	}
	issuedSecretSpec := piraeusiov1.LinstorSatelliteSpec{
		InternalTLS: &piraeusiov1.TLSConfigWithHandshakeDaemon{TLSConfig: piraeusiov1.TLSConfig{SecretName: secretName}},
	}

	sat := &piraeusiov1.LinstorSatellite{ObjectMeta: metav1.ObjectMeta{Name: nodeName, UID: "satellite-uid"}}

	satelliteRef := metav1.OwnerReference{
		APIVersion: piraeusiov1.GroupVersion.String(),
		Kind:       "LinstorSatellite",
		Name:       sat.Name,
		UID:        sat.UID,
	}
	// The reference cert-manager sets with --enable-certificate-owner-ref. It must be kept.
	certRef := metav1.OwnerReference{
		APIVersion: certmanagerv1.SchemeGroupVersion.String(),
		Kind:       certmanagerv1.CertificateKind,
		Name:       certName,
		UID:        "cert-uid",
		Controller: ptr.To(true),
	}

	certificate := func(controlled bool) *certmanagerv1.Certificate {
		cert := &certmanagerv1.Certificate{
			ObjectMeta: metav1.ObjectMeta{Name: certName, Namespace: namespace, UID: "cert-uid"},
			Spec:       certmanagerv1.CertificateSpec{SecretName: secretName, IssuerRef: *issuer},
		}
		if controlled {
			ref := satelliteRef
			ref.Controller = ptr.To(true)
			cert.OwnerReferences = []metav1.OwnerReference{ref}
		}

		return cert
	}

	secret := func(annotatedFor string, refs ...metav1.OwnerReference) *corev1.Secret {
		s := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: secretName, Namespace: namespace, UID: "secret-uid", OwnerReferences: refs}}
		if annotatedFor != "" {
			s.Annotations = map[string]string{certmanagerv1.CertificateNameKey: annotatedFor}
		}

		return s
	}

	own := func(ctx context.Context, r *LinstorSatelliteReconciler, sat *piraeusiov1.LinstorSatellite) {
		cert, err := r.internalTLSCertificate(ctx, sat)
		require.NoError(t, err)

		if cert != nil {
			require.NoError(t, r.addInternalTLSSecretOwner(ctx, sat, cert))
		}
	}
	deleteCert := func(ctx context.Context, r *LinstorSatelliteReconciler, sat *piraeusiov1.LinstorSatellite) {
		r.deleteInternalTLSCertificate(ctx, sat)
	}

	testcases := []struct {
		name         string
		spec         piraeusiov1.LinstorSatelliteSpec
		cert         *certmanagerv1.Certificate
		secret       *corev1.Secret
		secretName   string
		call         func(context.Context, *LinstorSatelliteReconciler, *piraeusiov1.LinstorSatellite)
		expectedRefs []metav1.OwnerReference
		expectNoCert bool
	}{
		{
			name:         "own issued Secret",
			spec:         certManagerSpec,
			cert:         certificate(true),
			secret:       secret(certName),
			call:         own,
			expectedRefs: []metav1.OwnerReference{satelliteRef},
		},
		{
			name: "own Secret named in Certificate",
			spec: certManagerSpec,
			// For example changed by a user patch.
			cert:         certificate(true),
			secret:       secret(certName),
			secretName:   "patched-tls",
			call:         own,
			expectedRefs: []metav1.OwnerReference{satelliteRef},
		},
		{
			name:         "own keeps Certificate reference",
			spec:         certManagerSpec,
			cert:         certificate(true),
			secret:       secret(certName, certRef),
			call:         own,
			expectedRefs: []metav1.OwnerReference{certRef, satelliteRef},
		},
		{
			name:         "own keeps Secret already owned",
			spec:         certManagerSpec,
			cert:         certificate(true),
			secret:       secret(certName, satelliteRef),
			call:         own,
			expectedRefs: []metav1.OwnerReference{satelliteRef},
		},
		{
			name: "own ignores Secret without annotation",
			spec: certManagerSpec,
			cert: certificate(true),
			// For example a Secret created by the user before cert-manager was configured.
			secret: secret(""),
			call:   own,
		},
		{
			name:   "own ignores Secret issued for another Certificate",
			spec:   certManagerSpec,
			cert:   certificate(true),
			secret: secret("linstor-satellite.node2"),
			call:   own,
		},
		{
			name:   "own ignores Certificate not controlled by satellite",
			spec:   certManagerSpec,
			cert:   certificate(false),
			secret: secret(certName),
			call:   own,
		},
		{
			name:   "own without Certificate",
			spec:   certManagerSpec,
			secret: secret(certName),
			call:   own,
		},
		{
			name: "own before Certificate is pruned after switching from cert-manager",
			spec: issuedSecretSpec,
			cert: certificate(true),
			// Deleted together with the satellite instead of never.
			secret:       secret(certName),
			call:         own,
			expectedRefs: []metav1.OwnerReference{satelliteRef},
		},
		{
			name: "own without issued Secret",
			spec: certManagerSpec,
			cert: certificate(true),
			call: own,
		},
		{
			name:         "delete Certificate and own Secret",
			spec:         certManagerSpec,
			cert:         certificate(true),
			secret:       secret(certName),
			call:         deleteCert,
			expectedRefs: []metav1.OwnerReference{satelliteRef},
			expectNoCert: true,
		},
		{
			name:   "delete keeps Certificate not controlled by satellite",
			spec:   certManagerSpec,
			cert:   certificate(false),
			secret: secret(certName),
			call:   deleteCert,
		},
		{
			name:   "delete without Certificate",
			spec:   certManagerSpec,
			secret: secret(certName),
			call:   deleteCert,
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

			lsat := sat.DeepCopy()
			lsat.Spec = tcase.spec

			name := secretName
			if tcase.secretName != "" {
				name = tcase.secretName
				if tcase.cert != nil {
					tcase.cert.Spec.SecretName = name
				}
				if tcase.secret != nil {
					tcase.secret.Name = name
				}
			}

			var initial []client.Object
			if tcase.cert != nil {
				initial = append(initial, tcase.cert)
			}
			if tcase.secret != nil {
				initial = append(initial, tcase.secret)
			}

			cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(initial...).Build()
			r := &LinstorSatelliteReconciler{Client: cl, Scheme: scheme, Namespace: namespace}

			tcase.call(ctx, r, lsat)

			var cert certmanagerv1.Certificate
			err := cl.Get(ctx, types.NamespacedName{Namespace: namespace, Name: certName}, &cert)
			if tcase.expectNoCert {
				assert.True(t, k8serrors.IsNotFound(err), "expected Certificate to be deleted, got %v", err)
			} else if tcase.cert != nil {
				assert.NoError(t, err)
			}

			if tcase.secret == nil {
				return
			}

			var actual corev1.Secret
			err = cl.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, &actual)
			require.NoError(t, err)
			assert.ElementsMatch(t, tcase.expectedRefs, actual.OwnerReferences)
		})
	}
}
