package main

import (
	"context"
	"flag"
	"os"

	_ "k8s.io/client-go/plugin/pkg/client/auth"

	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	"github.com/downlinklabs/downlink/api/internal/httpapi"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/pkg/builder"
)

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(wfv1.AddToScheme(scheme))
	utilruntime.Must(downlinkv1alpha1.AddToScheme(scheme))
}

func main() {
	var apiKey string
	var clusterID string
	var bindAddress string

	flag.StringVar(&apiKey, "api-key", "", "Bearer token required on all /api/v1 requests")
	flag.StringVar(&clusterID, "cluster-id", "default", "Stable identifier for this cluster, returned on every resource")
	flag.StringVar(&bindAddress, "bind-address", ":8082", "Address the HTTP API server listens on")

	opts := zap.Options{Development: true}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	if apiKey == "" {
		setupLog.Error(nil, "--api-key is required")
		os.Exit(1)
	}

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme: scheme,
		// No controllers — this manager exists solely to drive the cache and
		// provide a cache-backed client for the HTTP handlers.
		HealthProbeBindAddress: "0",
		Metrics:                metricsserver.Options{BindAddress: "0"},
	})
	if err != nil {
		setupLog.Error(err, "unable to start manager")
		os.Exit(1)
	}

	// Register a field index on SyntheticTestRun.spec.name so ListRuns can
	// use MatchingFields for efficient cache-backed queries.
	if err := mgr.GetFieldIndexer().IndexField(
		context.Background(),
		&downlinkv1alpha1.SyntheticTestRun{},
		"spec.name",
		func(obj client.Object) []string {
			run, ok := obj.(*downlinkv1alpha1.SyntheticTestRun)
			if !ok {
				return nil
			}
			return []string{run.Spec.Name}
		},
	); err != nil {
		setupLog.Error(err, "unable to register SyntheticTestRun field index")
		os.Exit(1)
	}

	store := httpapi.NewK8sStore(mgr.GetClient(), clusterID)

	wb := &builder.DefaultWorkflowBuilder{}
	server := httpapi.NewServer(bindAddress, apiKey, clusterID, store, mgr.GetClient(), mgr.GetScheme(), wb)

	if err := mgr.Add(server); err != nil {
		setupLog.Error(err, "unable to add API server to manager")
		os.Exit(1)
	}

	setupLog.Info("starting API server", "address", bindAddress, "clusterID", clusterID)
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "problem running manager")
		os.Exit(1)
	}
}
