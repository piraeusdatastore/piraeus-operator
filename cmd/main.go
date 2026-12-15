/*
Copyright 2022.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"flag"
	"os"
	"time"

	lapi "github.com/LINBIT/golinstor/client"
	certmanagerv1 "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	"golang.org/x/time/rate"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"
	ctrl "sigs.k8s.io/controller-runtime"
	crtController "sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	piraeusiov1 "github.com/piraeusdatastore/piraeus-operator/v2/api/v1"
	"github.com/piraeusdatastore/piraeus-operator/v2/internal/controller"
	piraeuswebhook "github.com/piraeusdatastore/piraeus-operator/v2/internal/webhook"
	webhookv1 "github.com/piraeusdatastore/piraeus-operator/v2/internal/webhook/v1"
	"github.com/piraeusdatastore/piraeus-operator/v2/pkg/clusterapi"
	"github.com/piraeusdatastore/piraeus-operator/v2/pkg/linstorhelper"
	"github.com/piraeusdatastore/piraeus-operator/v2/pkg/podexec"
	"github.com/piraeusdatastore/piraeus-operator/v2/pkg/vars"
	//+kubebuilder:scaffold:imports
)

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(certmanagerv1.AddToScheme(scheme))

	utilruntime.Must(piraeusiov1.AddToScheme(scheme))
	//+kubebuilder:scaffold:scheme
}

func main() {
	var metricsAddr string
	var enableLeaderElection bool
	var probeAddr string
	var namespace string
	var pullSecret string
	var imageConfigMapName string
	var clusterApiKubeconfig string
	var linstorApiQps float64
	var nodeCacheDuration time.Duration
	var resourceCacheDuration time.Duration
	var requeueInterval time.Duration
	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "The address the metric endpoint binds to.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. "+
			"Enabling this will ensure there is only one active controller manager.")
	flag.StringVar(&namespace, "namespace", os.Getenv("NAMESPACE"), "The namespace to create resources in.")
	flag.StringVar(&pullSecret, "pull-secret", os.Getenv("PULL_SECRET"), "The pull secret to use for all containers")
	flag.StringVar(&imageConfigMapName, "image-config-map-name", os.Getenv("IMAGE_CONFIG_MAP_NAME"), "Config map holding default images to use")
	flag.StringVar(&clusterApiKubeconfig, "cluster-api-kubeconfig", os.Getenv("CLUSTER_API_KUBECONFIG"), "Path to a kubeconfig file to use for interacting with ClusterAPI resources. Setting this to '<none>' disables ClusterAPI integration.")
	flag.Float64Var(&linstorApiQps, "linstor-api-qps", 100.0, "Limit requests to the LINSTOR API to this many queries per second")
	flag.DurationVar(&nodeCacheDuration, "linstor-node-cache-duration", 1*time.Minute, "Duration for which the results of node and storage pool related API responses should be cached.")
	flag.DurationVar(&resourceCacheDuration, "linstor-resource-cache-duration", 1*time.Minute, "Duration for which the results of resource and snapshot related API responses should be cached.")
	flag.DurationVar(&requeueInterval, "requeue-interval", 1*time.Minute, "Maximum time between reconciliation, even if no Kubernetes resource change was detected.")
	opts := zap.Options{
		Development: true,
	}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	if namespace == "" {
		setupLog.Info("No namespace specified, defaulting to operator namespace")
		raw, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/namespace")
		if err != nil {
			setupLog.Error(err, "unable to detect operator namespace")
			os.Exit(1)
		}
		namespace = string(raw)
	}

	linstorOpts := []lapi.Option{
		linstorhelper.PerClusterRateLimiter(rate.Limit(linstorApiQps), 1),
		linstorhelper.PerClusterNodeCache(nodeCacheDuration),
		linstorhelper.PerClusterResourceCache(resourceCacheDuration),
	}

	restCfg := ctrl.GetConfigOrDie()

	clientset, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		setupLog.Error(err, "unable to create kubernetes clientset")
		os.Exit(1)
	}

	machineClientCfg := restCfg
	if clusterApiKubeconfig == "<none>" {
		machineClientCfg = nil
	} else if clusterApiKubeconfig != "" {
		rawCfg, err := os.ReadFile(clusterApiKubeconfig)
		if err != nil {
			setupLog.Error(err, "unable to read cluster api kubeconfig")
			os.Exit(1)
		}

		clientCfg, err := clientcmd.NewClientConfigFromBytes(rawCfg)
		if err != nil {
			setupLog.Error(err, "unable to parse cluster api kubeconfig")
			os.Exit(1)
		}

		machineClientCfg, err = clientCfg.ClientConfig()
		if err != nil {
			setupLog.Error(err, "unable to create rest config for cluster api kubeconfig")
			os.Exit(1)
		}
	}

	// We use a special client for ClusterAPI:
	// 1. because we run into trouble with the default caching, as we try to restrict the cache to our own namespace,
	//    but the Machine objects are likely in a completely different namespace.
	// 2. because this is a nice way for users to specify another kubeconfig just for Machines. The ClusterAPI object
	//    might be in a completely different Kubernetes cluster.
	// 3. because this gives us a way to disable ClusterAPI integration by not configuring the client.
	var machineClient *clusterapi.Client
	if machineClientCfg != nil {
		cl, err := clusterapi.NewClientForConfig(machineClientCfg)
		if err != nil {
			setupLog.Error(err, "unable to create cluster api client")
			os.Exit(1)
		}

		machineClient = cl
	}

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	klog.SetLogger(ctrl.Log)
	mgr, err := ctrl.NewManager(restCfg, ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: metricsAddr},
		WebhookServer:          webhook.NewServer(webhook.Options{Port: 9443}),
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         enableLeaderElection,
		LeaderElectionID:       vars.OperatorName,
		Cache:                  cache.Options{DefaultNamespaces: map[string]cache.Config{namespace: {}}},
	})
	if err != nil {
		setupLog.Error(err, "unable to start manager")
		os.Exit(1)
	}

	if err = (&controller.LinstorClusterReconciler{
		Client:             mgr.GetClient(),
		Scheme:             mgr.GetScheme(),
		Namespace:          namespace,
		ImageConfigMapName: imageConfigMapName,
		PullSecret:         pullSecret,
		RequeueInterval:    requeueInterval,
		LinstorClientOpts:  linstorOpts,
	}).SetupWithManager(mgr, crtController.Options{}); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "LinstorCluster")
		os.Exit(1)
	}
	if err = (&controller.LinstorSatelliteReconciler{
		Client:             mgr.GetClient(),
		MachineClient:      machineClient,
		Scheme:             mgr.GetScheme(),
		Namespace:          namespace,
		ImageConfigMapName: imageConfigMapName,
		RequeueInterval:    requeueInterval,
		LinstorClientOpts:  linstorOpts,
		PodExecutor:        podexec.NewExecutor(restCfg, clientset),
	}).SetupWithManager(mgr, crtController.Options{}); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "LinstorSatellite")
		os.Exit(1)
	}
	if err = (&controller.LinstorNodeConnectionReconciler{
		Client:            mgr.GetClient(),
		Scheme:            mgr.GetScheme(),
		Namespace:         namespace,
		RequeueInterval:   requeueInterval,
		LinstorClientOpts: linstorOpts,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "LinstorNodeConnection")
		os.Exit(1)
	}
	if err = webhookv1.SetupLinstorClusterWebhookWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create webhook", "webhook", "LinstorCluster")
		os.Exit(1)
	}
	if err = webhookv1.SetupLinstorSatelliteWebhookWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create webhook", "webhook", "LinstorSatellite")
		os.Exit(1)
	}
	if err = webhookv1.SetupLinstorSatelliteConfigurationWebhookWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create webhook", "webhook", "LinstorSatelliteConfiguration")
		os.Exit(1)
	}
	if err = webhookv1.SetupLinstorNodeConnectionWebhookWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create webhook", "webhook", "LinstorNodeConnection")
		os.Exit(1)
	}
	//+kubebuilder:scaffold:builder

	if err = ctrl.NewWebhookManagedBy(mgr, &storagev1.StorageClass{}).
		WithValidator(&piraeuswebhook.StorageClass{}).
		Complete(); err != nil {
		setupLog.Error(err, "unable to create webhook", "webhook", "StorageClass")
		os.Exit(1)
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("webhook", mgr.GetWebhookServer().StartedChecker()); err != nil {
		setupLog.Error(err, "unable to set up webhook ready check")
		os.Exit(1)
	}

	setupLog.Info("starting manager", "version", vars.Version)
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}
