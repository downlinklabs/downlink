package fetcher

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	"github.com/downlinklabs/downlink/fetcher/internal/git"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	"github.com/downlinklabs/downlink/operator/pkg/redact"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const maxHistory = 3

// Resolver turns a git ref into a full commit SHA.
type Resolver interface {
	Resolve(ctx context.Context, url, ref string) (string, error)
}

// Preparer checks out the given paths of one commit.
type Preparer interface {
	Prepare(ctx context.Context, url, sha string, paths []string) (*git.Prepared, error)
}

// Reconciler keeps status.source of git-source SyntheticTests in step with their repositories.
type Reconciler struct {
	client.Client
	Resolver     Resolver
	Preparer     Preparer
	Store        *Store
	Signer       *Signer
	PollInterval time.Duration
	PullTimeout  time.Duration
	Now          func() time.Time
	Metrics      *Metrics

	preparedMu sync.Mutex
	prepared   map[string]string
}

func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	test := &downlinkv1alpha1.SyntheticTest{}
	if err := r.Get(ctx, req.NamespacedName, test); err != nil {
		if apierrors.IsNotFound(err) {
			r.Metrics.Forget(req.Namespace, req.Name)
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if test.Spec.Source.Type() != downlinkv1alpha1.SourceTypeGit {
		r.Metrics.Forget(test.Namespace, test.Name)
		if test.Status.Source != nil {
			return ctrl.Result{}, ignoreGone(PatchSource(ctx, r.Client, test, nil))
		}
		return ctrl.Result{}, nil
	}

	next := r.nextStatus(ctx, test)
	r.resign(test, next)
	if !equality.Semantic.DeepEqual(next, test.Status.Source) {
		if err := PatchSource(ctx, r.Client, test, next); err != nil {
			return ctrl.Result{}, ignoreGone(err)
		}
	}
	return ctrl.Result{RequeueAfter: r.PollInterval}, nil
}

func (r *Reconciler) nextStatus(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) *downlinkv1alpha1.SourceStatus {
	current := test.Status.Source
	next := &downlinkv1alpha1.SourceStatus{}
	if current != nil {
		next = current.DeepCopy()
	}
	next.ObservedGeneration = test.Generation

	entry, err := r.prepare(ctx, test)
	if err != nil {
		next.LastError = r.sourceError(err)
		return next
	}
	next.LastError = nil
	r.Metrics.CheckSucceeded(test.Namespace, test.Name)
	sameRevision := len(next.History) > 0 && next.History[0].Revision == entry.Revision &&
		next.History[0].SourceHash == entry.SourceHash
	switch {
	case sameRevision && next.History[0].Digest == entry.Digest:
		return next
	case sameRevision:
		next.History[0] = *entry
	default:
		next.History = append([]downlinkv1alpha1.SourceRevision{*entry}, next.History...)
	}
	if len(next.History) > maxHistory {
		next.History = next.History[:maxHistory]
	}
	next.Revision, next.SourceHash, next.Digest, next.URL = entry.Revision, entry.SourceHash, entry.Digest, entry.URL
	return next
}

func (r *Reconciler) resign(test *downlinkv1alpha1.SyntheticTest, source *downlinkv1alpha1.SourceStatus) {
	for i := range source.History {
		source.History[i].URL = r.Signer.URL(test.Namespace, test.Name, source.History[i].Revision)
	}
	if source.Revision != "" {
		source.URL = r.Signer.URL(test.Namespace, test.Name, source.Revision)
	}
}

func (r *Reconciler) prepare(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) (*downlinkv1alpha1.SourceRevision, error) {
	source := test.Spec.Source.Git
	if !git.SupportedURL(source.URL) || source.SecretRef != nil {
		return nil, &git.Error{Reason: downlinkv1alpha1.FetchFailureUnknown, Message: git.UnsupportedSchemeMessage}
	}
	ctx, cancel := context.WithTimeout(ctx, r.PullTimeout)
	defer cancel()

	sha, err := r.Resolver.Resolve(ctx, source.URL, source.Ref)
	if err != nil {
		return nil, err
	}
	hash := downlinkv1alpha1.ExternalSourceHash(test.Spec.Source)
	if current := test.Status.Source; current != nil && len(current.History) > 0 {
		head := current.History[0]
		if head.Revision == sha && head.SourceHash == hash && r.Store.Has(head.Digest) {
			return head.DeepCopy(), nil
		}
	}

	digest, err := r.preparedDigest(ctx, source, sha)
	if err != nil {
		return nil, err
	}
	return &downlinkv1alpha1.SourceRevision{
		Revision:     sha,
		Digest:       digest,
		SourceHash:   hash,
		URL:          r.Signer.URL(test.Namespace, test.Name, sha),
		PreparedTime: metav1.NewTime(r.Now()),
	}, nil
}

func preparedKey(url, sha, path string) string { return url + "|" + sha + "|" + path }

func (r *Reconciler) lookupPrepared(url, sha, path string) (string, bool) {
	r.preparedMu.Lock()
	defer r.preparedMu.Unlock()
	digest, ok := r.prepared[preparedKey(url, sha, path)]
	return digest, ok && r.Store.Has(digest)
}

func (r *Reconciler) recordPrepared(url, sha, path, digest string) {
	r.preparedMu.Lock()
	defer r.preparedMu.Unlock()
	if r.prepared == nil {
		r.prepared = map[string]string{}
	}
	r.prepared[preparedKey(url, sha, path)] = digest
}

func (r *Reconciler) preparedDigest(ctx context.Context, source *downlinkv1alpha1.GitSource, sha string) (string, error) {
	if digest, ok := r.lookupPrepared(source.URL, sha, source.Path); ok {
		return digest, nil
	}
	paths, err := r.sharedPaths(ctx, source)
	if err != nil {
		return "", err
	}
	prepared, err := r.Preparer.Prepare(ctx, source.URL, sha, paths)
	if err != nil {
		r.Metrics.pull(err)
		return "", err
	}
	if prepared.Fetched {
		r.Metrics.pull(nil)
	}
	defer prepared.Cleanup()
	if missing := prepared.Missing[source.Path]; missing != nil {
		return "", missing
	}
	for path, dir := range prepared.Dirs {
		data, _, err := Archive(dir, prepared.CommitTime)
		if err != nil {
			return "", err
		}
		digest, err := r.Store.Put(data)
		if err != nil {
			return "", err
		}
		r.recordPrepared(source.URL, sha, path, digest)
	}
	digest, _ := r.lookupPrepared(source.URL, sha, source.Path)
	return digest, nil
}

func (r *Reconciler) sharedPaths(ctx context.Context, source *downlinkv1alpha1.GitSource) ([]string, error) {
	tests := &downlinkv1alpha1.SyntheticTestList{}
	if err := r.List(ctx, tests); err != nil {
		return nil, err
	}
	key := SourceKey(source.URL, source.Ref)
	seen := map[string]bool{source.Path: true}
	paths := []string{source.Path}
	for _, test := range tests.Items {
		other := test.Spec.Source.Git
		if other == nil || other.SecretRef != nil || seen[other.Path] || SourceKey(other.URL, other.Ref) != key {
			continue
		}
		if _, ok := git.CleanPath(other.Path); !ok {
			continue
		}
		seen[other.Path] = true
		paths = append(paths, other.Path)
	}
	return paths, nil
}

func (r *Reconciler) sourceError(err error) *downlinkv1alpha1.SourceError {
	sourceErr := &downlinkv1alpha1.SourceError{
		Reason:  downlinkv1alpha1.FetchFailureUnknown,
		Message: redact.Message(err.Error()),
		Time:    metav1.NewTime(r.Now()),
	}
	var gitErr *git.Error
	if errors.As(err, &gitErr) {
		sourceErr.Reason, sourceErr.Message = gitErr.Reason, redact.Message(gitErr.Message)
	}
	if sourceErr.Reason == downlinkv1alpha1.FetchFailureTimeout {
		sourceErr.Message = fmt.Sprintf("pull did not finish within %s", r.PullTimeout)
	}
	return sourceErr
}

// Reprepare rebuilds archives that status.source still references but the store no longer holds, for example
// after a restart without persistent storage. It re-fetches the recorded revisions and never resolves refs.
func (r *Reconciler) Reprepare(ctx context.Context) error {
	tests := &downlinkv1alpha1.SyntheticTestList{}
	if err := r.List(ctx, tests); err != nil {
		return err
	}
	var errs []error
	for i := range tests.Items {
		if err := r.reprepareTest(ctx, &tests.Items[i]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *Reconciler) reprepareTest(ctx context.Context, test *downlinkv1alpha1.SyntheticTest) error {
	source := test.Spec.Source.Git
	if source == nil || test.Status.Source == nil {
		return nil
	}
	hash := downlinkv1alpha1.ExternalSourceHash(test.Spec.Source)
	next := test.Status.Source.DeepCopy()
	changed := false
	for i, entry := range next.History {
		if entry.SourceHash != hash || r.Store.Has(entry.Digest) {
			continue
		}
		digest, err := r.rebuild(ctx, source, entry)
		if err != nil {
			return fmt.Errorf("re-prepare %s/%s revision %s: %w", test.Namespace, test.Name, entry.Revision, err)
		}
		if digest != entry.Digest {
			next.History[i].Digest = digest
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if len(next.History) > 0 {
		next.Digest = next.History[0].Digest
	}
	return ignoreGone(PatchSource(ctx, r.Client, test, next))
}

func (r *Reconciler) rebuild(ctx context.Context, source *downlinkv1alpha1.GitSource,
	entry downlinkv1alpha1.SourceRevision) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, r.PullTimeout)
	defer cancel()
	prepared, err := r.Preparer.Prepare(ctx, source.URL, entry.Revision, []string{source.Path})
	if err != nil {
		return "", err
	}
	defer prepared.Cleanup()
	if missing := prepared.Missing[source.Path]; missing != nil {
		return "", missing
	}
	data, _, err := Archive(prepared.Dirs[source.Path], prepared.CommitTime)
	if err != nil {
		return "", err
	}
	return r.Store.Put(data)
}

func ignoreGone(err error) error {
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// SetupWithManager reconciles SyntheticTests when their spec changes and every poll interval thereafter.
func (r *Reconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&downlinkv1alpha1.SyntheticTest{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Named("fetcher").
		Complete(r)
}
