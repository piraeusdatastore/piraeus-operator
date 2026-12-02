package linstorhelper

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	linstor "github.com/LINBIT/golinstor"
	lapicache "github.com/LINBIT/golinstor/cache"
	lapi "github.com/LINBIT/golinstor/client"
	"golang.org/x/time/rate"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	piraeusv1 "github.com/piraeusdatastore/piraeus-operator/v2/api/v1"
	"github.com/piraeusdatastore/piraeus-operator/v2/pkg/vars"
)

// Client is a LINSTOR client with convenience functions.
type Client struct {
	*lapi.Client
}

var (
	// nodeCaches stores the node cache for clients, mapping base url to cache instance.
	nodeCaches sync.Map
	// nodeCaches stores the resource cache for clients, mapping base url to cache instance.
	resourceCaches sync.Map
	// rateLimiters stores the rate limiter for clients, mapping base url to rate limiter instance.
	rateLimiters sync.Map

	// transportsMu protects transports.
	transportsMu sync.Mutex
	// transports stores the HTTP transport for TLS clients, mapping the client secret to a transport instance.
	transports = map[types.NamespacedName]*cachedTransport{}
)

// transportIdleConnTimeout is how long an idle connection to the LINSTOR Controller is kept open.
const transportIdleConnTimeout = 90 * time.Second

type cachedTransport struct {
	fingerprint [sha256.Size]byte
	transport   *http.Transport
}

// PerClusterNodeCache creates a node cache for each distinct cluster.
//
// Client(s) pointing to the same URL will share a cache.
func PerClusterNodeCache(timeout time.Duration) lapi.Option {
	return func(c *lapi.Client) error {
		cache, _ := nodeCaches.LoadOrStore(c.BaseURL().String(), &lapicache.NodeCache{Timeout: timeout})
		return lapicache.WithCaches(cache.(*lapicache.NodeCache))(c)
	}
}

// PerClusterResourceCache creates a resource cache for each distinct cluster.
//
// Client(s) pointing to the same URL will share a cache.
func PerClusterResourceCache(timeout time.Duration) lapi.Option {
	return func(c *lapi.Client) error {
		cache, _ := resourceCaches.LoadOrStore(c.BaseURL().String(), &lapicache.ResourceCache{Timeout: timeout})
		return lapicache.WithCaches(cache.(*lapicache.ResourceCache))(c)
	}
}

// PerClusterRateLimiter creates a rate limiter for each distinct cluster.
//
// Client(s) pointing to the same URL will share a rate limiter.
func PerClusterRateLimiter(r rate.Limit, b int) lapi.Option {
	return func(c *lapi.Client) error {
		limiter, _ := rateLimiters.LoadOrStore(c.BaseURL().String(), rate.NewLimiter(r, b))
		return lapi.Limiter(limiter.(*rate.Limiter))(c)
	}
}

// NewClientForCluster returns a LINSTOR client for a LINSTOR Controller managed by the operator.
func NewClientForCluster(ctx context.Context, cl client.Client, namespace string, ref *piraeusv1.ClusterReference, options ...lapi.Option) (*Client, error) {
	var opts []lapi.Option

	if ref.ExternalController != nil {
		opts = append(opts, lapi.Controllers(strings.Split(ref.ExternalController.URL, ",")))
	} else {
		services := corev1.ServiceList{}
		err := cl.List(ctx, &services, client.InNamespace(namespace), client.MatchingLabels{
			"app.kubernetes.io/instance":  ref.Name,
			"app.kubernetes.io/component": "linstor-controller",
		})
		if err != nil {
			return nil, err
		}

		if len(services.Items) != 1 {
			return nil, nil
		}

		s := services.Items[0]

		scheme, port, ok := extractSchemeAndPort(&s)
		if !ok {
			return nil, nil
		}

		opts = append(opts, lapi.BaseURL(&url.URL{
			Scheme: scheme,
			Host:   fmt.Sprintf("%s.%s.svc:%d", s.Name, s.Namespace, port),
		}))
	}

	if ref.ClientSecretName != "" {
		var secret corev1.Secret
		err := cl.Get(ctx, types.NamespacedName{Name: ref.ClientSecretName, Namespace: namespace}, &secret)
		if err != nil {
			return nil, err
		}

		caRoot, err := caReferenceToCert(ctx, ref.CAReference, namespace, cl)
		if err != nil {
			return nil, err
		}

		transport, err := transportForSecret(&secret, caRoot)
		if err != nil {
			return nil, err
		}

		opts = append(opts, lapi.HTTPClient(&http.Client{Transport: transport}))
	}

	opts = append(opts,
		lapi.UserAgent(vars.OperatorName+"/"+vars.Version),
		lapi.Log(&logrAdapter{log.FromContext(ctx)}),
	)

	c, err := lapi.NewClient(append(opts, options...)...)
	if err != nil {
		return nil, err
	}

	return &Client{c}, nil
}

// extractSchemeAndPort returns the preferred connection scheme and port from the service.
// It prefers HTTPS connections when it finds a "secure-api" port and falls back to the "api" service otherwise.
// If no suitable port was found, the last argument will return false.
func extractSchemeAndPort(svc *corev1.Service) (string, int32, bool) {
	var port int32
	var scheme string
	found := false

	for _, p := range svc.Spec.Ports {
		if p.Name == "secure-api" {
			return "https", p.Port, true
		}

		if p.Name == "api" {
			port = p.Port
			scheme = "http"
			found = true
		}
	}

	return scheme, port, found
}

// transportForSecret returns an HTTP transport using the TLS material from the secret.
//
// Client(s) using the same secret share a transport, so connections to the LINSTOR Controller are reused instead of
// leaving a new idle connection behind on every reconcile. When the TLS material changes, the previous transport is
// replaced and its idle connections are closed.
func transportForSecret(secret *corev1.Secret, caRoot []byte) (*http.Transport, error) {
	key := types.NamespacedName{Name: secret.Name, Namespace: secret.Namespace}
	fingerprint := tlsFingerprint(secret, caRoot)

	transportsMu.Lock()
	defer transportsMu.Unlock()

	cached, ok := transports[key]
	if ok && cached.fingerprint == fingerprint {
		return cached.transport, nil
	}

	tlsConfig, err := secretToTlsConfig(secret, caRoot)
	if err != nil {
		return nil, err
	}

	transport := &http.Transport{
		TLSClientConfig: tlsConfig,
		IdleConnTimeout: transportIdleConnTimeout,
	}

	if ok {
		cached.transport.CloseIdleConnections()
	}

	transports[key] = &cachedTransport{fingerprint: fingerprint, transport: transport}

	return transport, nil
}

func tlsFingerprint(secret *corev1.Secret, caRoot []byte) [sha256.Size]byte {
	h := sha256.New()
	for _, b := range [][]byte{[]byte(secret.Type), secret.Data[corev1.TLSCertKey], secret.Data[corev1.TLSPrivateKeyKey], secret.Data["ca.crt"], caRoot} {
		_, _ = fmt.Fprintf(h, "%d:", len(b))
		_, _ = h.Write(b)
	}

	var sum [sha256.Size]byte
	copy(sum[:], h.Sum(nil))

	return sum
}

func secretToTlsConfig(secret *corev1.Secret, caRoot []byte) (*tls.Config, error) {
	if secret.Type != corev1.SecretTypeTLS {
		return nil, fmt.Errorf("secret '%s/%s' of type '%s', expected '%s'", secret.Namespace, secret.Name, secret.Type, corev1.SecretTypeTLS)
	}

	if caRoot == nil {
		caRoot = secret.Data["ca.crt"]
	}

	key := secret.Data[corev1.TLSPrivateKeyKey]
	cert := secret.Data[corev1.TLSCertKey]

	caPool := x509.NewCertPool()
	ok := caPool.AppendCertsFromPEM(caRoot)
	if !ok {
		return nil, fmt.Errorf("failed to parse CA root: %s", caRoot)
	}

	keyPair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, err
	}

	return &tls.Config{
		RootCAs:      caPool,
		Certificates: []tls.Certificate{keyPair},
	}, nil
}

func caReferenceToCert(ctx context.Context, caRef *piraeusv1.CAReference, namespace string, cl client.Client) ([]byte, error) {
	if caRef == nil {
		return nil, nil
	}

	switch caRef.Kind {
	case "Secret":
		var secret corev1.Secret
		err := cl.Get(ctx, types.NamespacedName{Namespace: namespace, Name: caRef.Name}, &secret)
		if err != nil {
			if apierrors.IsNotFound(err) && caRef.Optional != nil && *caRef.Optional {
				return nil, nil
			}

			return nil, err
		}

		return secret.Data[caRef.Key], nil
	case "ConfigMap":
		var cm corev1.ConfigMap
		err := cl.Get(ctx, types.NamespacedName{Namespace: namespace, Name: caRef.Name}, &cm)
		if err != nil {
			if apierrors.IsNotFound(err) && caRef.Optional != nil && *caRef.Optional {
				return nil, nil
			}

			return nil, err
		}

		return []byte(cm.Data[caRef.Key]), nil
	default:
		panic("unsupported CA reference kind")
	}
}

// CreateOrUpdateNode ensures a node in LINSTOR matches the given node object.
func (c *Client) CreateOrUpdateNode(ctx context.Context, node lapi.Node) (*lapi.Node, error) {
	props, err := appliedInterfaceAnnotation(&node)
	if err != nil {
		return nil, err
	}

	node.Props[NodeInterfaceProperty] = props

	existingNode, err := c.Nodes.Get(ctx, node.Name)
	if err != nil {
		// For 404
		if !errors.Is(err, lapi.NotFoundError) {
			return nil, fmt.Errorf("unable to get node %s: %w", node.Name, err)
		}

		// Node doesn't exist, create it.
		node.Props = UpdateLastApplyProperty(node.Props)
		if err := c.Nodes.Create(ctx, node); err != nil {
			return nil, fmt.Errorf("unable to create node %s: %w", node.Name, err)
		}

		newNode, err := c.Nodes.Get(ctx, node.Name)
		if err != nil {
			return nil, fmt.Errorf("unable to get newly created node %s: %w", node.Name, err)
		}

		existingNode = newNode
	}

	modification := MakePropertiesModification(existingNode.Props, node.Props)
	if modification != nil {
		err := c.Nodes.Modify(ctx, node.Name, lapi.NodeModify{GenericPropsModify: *modification})
		if err != nil {
			return nil, err
		}
	}

	for _, nic := range node.NetInterfaces {
		err = c.ensureWantedInterface(ctx, existingNode, nic)
		if err != nil {
			return nil, fmt.Errorf("failed to update network interface: %w", err)
		}
	}

	managedNics := managedInterfaces(&existingNode)
	for _, existingNic := range existingNode.NetInterfaces {
		if !slices.Contains(managedNics, existingNic.Name) {
			// Not managed by Operator
			continue
		}

		if slices.ContainsFunc(node.NetInterfaces, func(netInterface lapi.NetInterface) bool {
			return netInterface.Name == existingNic.Name
		}) {
			// Interface should exist, do not delete
			continue
		}

		err := c.Nodes.DeleteNetinterface(ctx, node.Name, existingNic.Name)
		if err != nil {
			return nil, fmt.Errorf("failed to delete network interface %s: %w", existingNic.Name, err)
		}
	}

	return &existingNode, nil
}

func (c *Client) ensureWantedInterface(ctx context.Context, node lapi.Node, wanted lapi.NetInterface) error {
	for _, nodeIf := range node.NetInterfaces {
		if nodeIf.Name != wanted.Name {
			continue
		}

		// LINSTOR is sadly inconsistent with using "Plain" vs "PLAIN" in encryption types. Fixing it in linstor-common
		// (which is used to generate the constants in golinstor) was deemed too much effort, so we do the next best
		// thing: just ignore casing while comparing.
		if nodeIf.Address.Equal(wanted.Address) && strings.EqualFold(nodeIf.SatelliteEncryptionType, wanted.SatelliteEncryptionType) && nodeIf.SatellitePort == wanted.SatellitePort {
			return nil
		}

		return c.Nodes.ModifyNetInterface(ctx, node.Name, wanted.Name, wanted)
	}

	// Interface was not found, creating it now
	return c.Nodes.CreateNetInterface(ctx, node.Name, wanted)
}

func appliedInterfaceAnnotation(node *lapi.Node) (string, error) {
	result := make([]string, 0, len(node.NetInterfaces))

	for _, iface := range node.NetInterfaces {
		result = append(result, iface.Name)
	}

	slices.Sort(result)
	b, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("failed to encode node interfaces: %w", err)
	}

	return string(b), nil
}

var (
	// defaultManagedInterfaces is the interface names used by the Operator, used if no current node property is found.
	// Operator v1 used "default"
	// Operator v2 uses "default-ipv4" and "default-ipv6"
	defaultManagedInterfaces = []string{"default", "default-ipv4", "default-ipv6"}

	NodeInterfaceProperty = linstor.NamespcAuxiliary + "/" + vars.NodeInterfaceAnnotation
)

func managedInterfaces(node *lapi.Node) []string {
	val, ok := node.Props[NodeInterfaceProperty]
	if !ok {
		return defaultManagedInterfaces
	}

	var result []string
	err := json.Unmarshal([]byte(val), &result)
	if err != nil {
		return defaultManagedInterfaces
	}

	return result
}
