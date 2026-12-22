package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/downlinklabs/downlink/fetcher/internal/fetcher"
	"github.com/downlinklabs/downlink/fetcher/internal/git"

	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

const gcInterval = 10 * time.Minute

type config struct {
	bindAddress        string
	metricsBindAddress string
	dataDir            string
	pollInterval       time.Duration
	pullTimeout        time.Duration
	publicURL          string
	signingKeySecret   string
	namespace          string
}

func parseFlags() *config {
	cfg := &config{}
	flag.StringVar(&cfg.bindAddress, "bind-address", ":8080", "Address the download API listens on.")
	flag.StringVar(&cfg.metricsBindAddress, "metrics-bind-address", ":8081",
		"Address the metrics endpoint listens on.")
	flag.StringVar(&cfg.dataDir, "data-dir", "/var/lib/downlink-fetcher",
		"Directory for prepared content and repository caches.")
	flag.DurationVar(&cfg.pollInterval, "poll-interval", time.Minute,
		"How often each source is checked for a new revision.")
	flag.DurationVar(&cfg.pullTimeout, "pull-timeout", 2*time.Minute, "Time limit for one check or pull.")
	flag.StringVar(&cfg.publicURL, "public-url", "",
		"Base URL runs use to reach the download API, e.g. http://downlink-fetcher.downlink.svc:8080.")
	flag.StringVar(&cfg.signingKeySecret, "signing-key-secret", "downlink-fetcher-signing",
		"Secret in the fetcher's namespace holding the HMAC key for download URLs; created on first start.")
	flag.StringVar(&cfg.namespace, "namespace", os.Getenv("POD_NAMESPACE"),
		"Namespace the fetcher runs in (defaults to $POD_NAMESPACE).")
	return cfg
}

func main() {
	cfg := parseFlags()
	opts := zap.Options{}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	setupLog := ctrl.Log.WithName("setup")

	if cfg.publicURL == "" {
		setupLog.Error(errors.New("--public-url is required"), "invalid configuration")
		os.Exit(1)
	}
	if cfg.namespace == "" {
		setupLog.Error(errors.New("--namespace or $POD_NAMESPACE is required"), "invalid configuration")
		os.Exit(1)
	}

	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(downlinkv1alpha1.AddToScheme(scheme))

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: cfg.metricsBindAddress},
		HealthProbeBindAddress: "0",
	})
	if err != nil {
		setupLog.Error(err, "unable to create manager")
		os.Exit(1)
	}

	directClient, err := client.New(mgr.GetConfig(), client.Options{Scheme: scheme})
	if err != nil {
		setupLog.Error(err, "unable to create client")
		os.Exit(1)
	}
	signingKey, err := fetcher.EnsureSigningKey(context.Background(), directClient, cfg.namespace, cfg.signingKeySecret)
	if err != nil {
		setupLog.Error(err, "unable to load the signing key")
		os.Exit(1)
	}

	home := filepath.Join(cfg.dataDir, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		setupLog.Error(err, "unable to create data directory")
		os.Exit(1)
	}
	store := &fetcher.Store{Dir: cfg.dataDir}
	signer := &fetcher.Signer{Key: signingKey, BaseURL: cfg.publicURL}
	gitClient := &git.Client{Runner: git.NewExecRunner(home), CacheDir: cfg.dataDir}
	metrics := fetcher.NewMetrics(ctrlmetrics.Registry)
	metrics.Store = store
	resolver := &fetcher.CachingResolver{Inner: gitClient, TTL: cfg.pollInterval, Now: time.Now, Metrics: metrics}

	reconciler := &fetcher.Reconciler{
		Client:       mgr.GetClient(),
		Resolver:     resolver,
		Preparer:     gitClient,
		Store:        store,
		Signer:       signer,
		PollInterval: cfg.pollInterval,
		PullTimeout:  cfg.pullTimeout,
		Now:          time.Now,
		Metrics:      metrics,
	}
	if err := reconciler.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller")
		os.Exit(1)
	}

	var synced atomic.Bool
	server := &fetcher.Server{
		Store:     store,
		Signer:    signer,
		Histories: fetcher.ClientHistories{Reader: mgr.GetClient()},
		Log:       ctrl.Log.WithName("download"),
		Ready:     synced.Load,
		Metrics:   metrics,
	}
	if err := mgr.Add(&fetcher.HTTPRunnable{Addr: cfg.bindAddress, Handler: server.Handler()}); err != nil {
		setupLog.Error(err, "unable to add download server")
		os.Exit(1)
	}
	if err := mgr.Add(manager.RunnableFunc(func(ctx context.Context) error {
		if !mgr.GetCache().WaitForCacheSync(ctx) {
			return nil
		}
		synced.Store(true)
		if err := reconciler.Reprepare(ctx); err != nil {
			setupLog.Error(err, "re-preparing lost archives failed")
		}
		<-ctx.Done()
		return nil
	})); err != nil {
		setupLog.Error(err, "unable to add readiness tracker")
		os.Exit(1)
	}

	gc := &fetcher.GC{Reader: mgr.GetClient(), Store: store, RepoDir: filepath.Join(cfg.dataDir, "repos"),
		Grace: cfg.pollInterval, Now: time.Now}
	gcLog := ctrl.Log.WithName("gc")
	if err := mgr.Add(manager.RunnableFunc(func(ctx context.Context) error {
		gc.Start(ctx, gcInterval, func(err error) { gcLog.Error(err, "garbage collection failed") })
		return nil
	})); err != nil {
		setupLog.Error(err, "unable to add garbage collector")
		os.Exit(1)
	}

	setupLog.Info("starting downlink-fetcher", "bindAddress", cfg.bindAddress, "pollInterval", cfg.pollInterval)
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "manager stopped")
		os.Exit(1)
	}
}
