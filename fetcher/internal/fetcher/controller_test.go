package fetcher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/downlinklabs/downlink/fetcher/internal/git"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
)

type fakeResolver struct {
	mu    sync.Mutex
	shas  map[string]string
	err   error
	calls int
}

func (f *fakeResolver) set(url, sha string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shas[url] = sha
}

func (f *fakeResolver) Resolve(_ context.Context, url, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	return f.shas[url], nil
}

type fakePreparer struct {
	mu    sync.Mutex
	err   error
	calls [][]string
}

func (f *fakePreparer) Prepare(_ context.Context, _, sha string, paths []string) (*git.Prepared, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, paths)
	if f.err != nil {
		return nil, f.err
	}
	root, err := os.MkdirTemp("", "prepared-")
	if err != nil {
		return nil, err
	}
	dirs := map[string]string{}
	for _, p := range paths {
		dir := filepath.Join(root, strings.ReplaceAll(p+"x", "/", "_"))
		Expect(os.MkdirAll(dir, 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, "PASS"), []byte(sha+p), 0o644)).To(Succeed())
		dirs[p] = dir
	}
	return &git.Prepared{Dirs: dirs, CommitTime: time.Unix(1_700_000_000, 0),
		Cleanup: func() { _ = os.RemoveAll(root) }}, nil
}

const (
	fixtureURL = "https://git.example.test/tests.git"
	shaA       = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

type reconcilerFixture struct {
	url        string
	reconciler *Reconciler
	resolver   *fakeResolver
	preparer   *fakePreparer
	namespace  string
}

func newReconcilerFixture() *reconcilerFixture {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "fetcher-"}}
	Expect(k8sClient.Create(suiteCtx, ns)).To(Succeed())
	resolver := &fakeResolver{shas: map[string]string{}}
	preparer := &fakePreparer{}
	return &reconcilerFixture{
		url:       "https://git.example.test/" + ns.Name + ".git",
		namespace: ns.Name,
		resolver:  resolver,
		preparer:  preparer,
		reconciler: &Reconciler{
			Client:       k8sClient,
			Resolver:     resolver,
			Preparer:     preparer,
			Store:        &Store{Dir: GinkgoT().TempDir()},
			Signer:       &Signer{Key: []byte("0123456789abcdef0123456789abcdef"), BaseURL: fetcherBaseURL},
			PollInterval: time.Minute,
			PullTimeout:  time.Minute,
			Now:          func() time.Time { return time.Unix(1_800_000_000, 0) },
		},
	}
}

func (f *reconcilerFixture) createTest(name string, source downlinkv1alpha1.SyntheticTestSource) *downlinkv1alpha1.SyntheticTest {
	test := &downlinkv1alpha1.SyntheticTest{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: f.namespace},
		Spec:       downlinkv1alpha1.SyntheticTestSpec{Schedule: "* * * * *", Source: source},
	}
	Expect(k8sClient.Create(suiteCtx, test)).To(Succeed())
	return test
}

func (f *reconcilerFixture) reconcile(test *downlinkv1alpha1.SyntheticTest) reconcile.Result {
	result, err := f.reconciler.Reconcile(suiteCtx, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(test)})
	Expect(err).NotTo(HaveOccurred())
	return result
}

func (f *reconcilerFixture) source(test *downlinkv1alpha1.SyntheticTest) *downlinkv1alpha1.SourceStatus {
	stored := &downlinkv1alpha1.SyntheticTest{}
	Expect(k8sClient.Get(suiteCtx, client.ObjectKeyFromObject(test), stored)).To(Succeed())
	return stored.Status.Source
}

func gitSpec(url, ref, path string) downlinkv1alpha1.SyntheticTestSource {
	return downlinkv1alpha1.SyntheticTestSource{Git: &downlinkv1alpha1.GitSource{URL: url, Ref: ref, Path: path}}
}

var _ = Describe("Reconciler", func() {
	It("P1: prepares a new git source and records it in status.source", func() {
		f := newReconcilerFixture()
		f.resolver.set(f.url, shaA)
		test := f.createTest("p1", gitSpec(f.url, "main", "suite"))

		result := f.reconcile(test)

		Expect(result.RequeueAfter).To(Equal(time.Minute))
		source := f.source(test)
		Expect(source).NotTo(BeNil())
		Expect(source.Revision).To(Equal(shaA))
		Expect(source.SourceHash).To(Equal(downlinkv1alpha1.ExternalSourceHash(test.Spec.Source)))
		Expect(source.Digest).To(MatchRegexp(`^sha256:[0-9a-f]{64}$`))
		Expect(source.URL).To(Equal(f.reconciler.Signer.URL(f.namespace, "p1", shaA)))
		Expect(source.History).To(HaveLen(1))
		Expect(source.History[0].Revision).To(Equal(shaA))
		Expect(source.ObservedGeneration).To(Equal(test.Generation))
		Expect(source.LastError).To(BeNil())
		Expect(f.reconciler.Store.Has(source.Digest)).To(BeTrue())
		Expect(f.preparer.calls).To(Equal([][]string{{"suite"}}))
	})

	It("P5: ignores inline tests and removes a leftover status.source", func() {
		f := newReconcilerFixture()
		test := f.createTest("p5", downlinkv1alpha1.SyntheticTestSource{Inline: "test()"})
		test.Status.Source = &downlinkv1alpha1.SourceStatus{Revision: shaA}
		Expect(k8sClient.Status().Update(suiteCtx, test)).To(Succeed())

		f.reconcile(test)

		Expect(f.source(test)).To(BeNil())
		Expect(f.resolver.calls).To(BeZero())
	})

	DescribeTable("P7: reports sources that need git credentials support",
		func(source downlinkv1alpha1.SyntheticTestSource) {
			f := newReconcilerFixture()
			test := f.createTest("p7", source)

			f.reconcile(test)

			status := f.source(test)
			Expect(status).NotTo(BeNil())
			Expect(status.Revision).To(BeEmpty())
			Expect(status.History).To(BeEmpty())
			Expect(status.LastError).NotTo(BeNil())
			Expect(status.LastError.Reason).To(Equal(downlinkv1alpha1.FetchFailureUnknown))
			Expect(status.LastError.Message).To(Equal(git.UnsupportedSchemeMessage))
			Expect(f.preparer.calls).To(BeEmpty())
		},
		Entry("ssh URL", gitSpec("ssh://git@example.test/tests.git", "main", "")),
		Entry("secretRef", downlinkv1alpha1.SyntheticTestSource{Git: &downlinkv1alpha1.GitSource{
			URL: fixtureURL, Ref: "main", SecretRef: &corev1.LocalObjectReference{Name: "creds"}}}),
	)
})

const (
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	shaC = "cccccccccccccccccccccccccccccccccccccccc"
	shaD = "dddddddddddddddddddddddddddddddddddddddd"
)

var _ = Describe("Reconciler revisions", func() {
	It("P2: does not patch or re-prepare when the revision is unchanged", func() {
		f := newReconcilerFixture()
		f.resolver.set(f.url, shaA)
		test := f.createTest("p2", gitSpec(f.url, "main", ""))
		f.reconcile(test)
		before := &downlinkv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(suiteCtx, client.ObjectKeyFromObject(test), before)).To(Succeed())

		f.reconcile(test)

		after := &downlinkv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(suiteCtx, client.ObjectKeyFromObject(test), after)).To(Succeed())
		Expect(after.ResourceVersion).To(Equal(before.ResourceVersion))
		Expect(f.preparer.calls).To(HaveLen(1))
	})

	It("P3: prepends new revisions and keeps at most three", func() {
		f := newReconcilerFixture()
		test := f.createTest("p3", gitSpec(f.url, "main", ""))
		for _, sha := range []string{shaA, shaB, shaC, shaD} {
			f.resolver.set(f.url, sha)
			f.reconcile(test)
		}

		source := f.source(test)
		Expect(source.Revision).To(Equal(shaD))
		Expect(source.URL).To(Equal(f.reconciler.Signer.URL(f.namespace, "p3", shaD)))
		Expect(source.Digest).To(Equal(source.History[0].Digest))
		revisions := make([]string, 0, len(source.History))
		for _, entry := range source.History {
			revisions = append(revisions, entry.Revision)
		}
		Expect(revisions).To(Equal([]string{shaD, shaC, shaB}))
	})
})

var _ = Describe("Reconciler failures", func() {
	It("P4: records a failed pull without touching the last good revision, and clears it on success", func() {
		f := newReconcilerFixture()
		f.resolver.set(f.url, shaA)
		test := f.createTest("p4", gitSpec(f.url, "main", ""))
		f.reconcile(test)
		good := f.source(test)

		f.resolver.err = &git.Error{Reason: downlinkv1alpha1.FetchFailureUnreachable, Message: "could not resolve host: git.example.test"}
		f.reconcile(test)

		failed := f.source(test)
		Expect(failed.Revision).To(Equal(good.Revision))
		Expect(failed.History).To(Equal(good.History))
		Expect(failed.URL).To(Equal(good.URL))
		Expect(failed.LastError).NotTo(BeNil())
		Expect(failed.LastError.Reason).To(Equal(downlinkv1alpha1.FetchFailureUnreachable))
		Expect(failed.LastError.Message).To(Equal("could not resolve host: git.example.test"))

		f.resolver.err = nil
		f.reconcile(test)
		Expect(f.source(test).LastError).To(BeNil())
	})

	It("records a failure on a test that was never ready", func() {
		f := newReconcilerFixture()
		f.resolver.err = &git.Error{Reason: downlinkv1alpha1.FetchFailureNotFound, Message: "couldn't find remote ref mian"}
		test := f.createTest("never-ready", gitSpec(f.url, "mian", ""))

		f.reconcile(test)

		source := f.source(test)
		Expect(source.Revision).To(BeEmpty())
		Expect(source.LastError.Reason).To(Equal(downlinkv1alpha1.FetchFailureNotFound))
	})

	It("states the configured limit when a pull times out", func() {
		f := newReconcilerFixture()
		f.resolver.err = &git.Error{Reason: downlinkv1alpha1.FetchFailureTimeout, Message: "pull did not finish within the time limit"}
		test := f.createTest("timeout", gitSpec(f.url, "main", ""))

		f.reconcile(test)

		Expect(f.source(test).LastError.Message).To(Equal("pull did not finish within 1m0s"))
	})
})

var _ = Describe("Reconciler restart", func() {
	It("re-prepares the exact revisions whose archives were lost, without resolving the ref again", func() {
		f := newReconcilerFixture()
		f.resolver.set(f.url, shaA)
		test := f.createTest("restart", gitSpec(f.url, "main", "suite"))
		f.reconcile(test)
		source := f.source(test)
		Expect(f.reconciler.Store.Delete(source.Digest)).To(Succeed())
		resolves := f.resolver.calls

		err := f.reconciler.Reprepare(suiteCtx)
		if err != nil {
			Expect(err.Error()).NotTo(ContainSubstring(f.namespace + "/restart"))
		}

		Expect(f.reconciler.Store.Has(source.Digest)).To(BeTrue())
		Expect(f.resolver.calls).To(Equal(resolves))
		suiteCalls := 0
		for _, call := range f.preparer.calls {
			if len(call) == 1 && call[0] == "suite" {
				suiteCalls++
			}
		}
		Expect(suiteCalls).To(BeNumerically(">=", 2), "the initial preparation and the rebuild")
	})
})

var _ = Describe("Reconciler sharing", func() {
	It("prepares one commit once for every test that shares its source", func() {
		f := newReconcilerFixture()
		f.resolver.set(f.url, shaA)
		paths := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
		tests := make([]*downlinkv1alpha1.SyntheticTest, 0, len(paths))
		for i, p := range paths {
			tests = append(tests, f.createTest(fmt.Sprintf("share-%d", i), gitSpec(f.url, "main", p)))
		}

		for _, test := range tests {
			f.reconcile(test)
		}

		Expect(f.preparer.calls).To(HaveLen(1))
		Expect(f.preparer.calls[0]).To(ConsistOf(paths))
		urls := map[string]bool{}
		for _, test := range tests {
			source := f.source(test)
			Expect(source.Revision).To(Equal(shaA))
			Expect(f.reconciler.Store.Has(source.Digest)).To(BeTrue())
			urls[source.URL] = true
		}
		Expect(urls).To(HaveLen(len(tests)))
	})

	It("gives identical declarations in different namespaces their own URLs but one stored archive", func() {
		first := newReconcilerFixture()
		second := newReconcilerFixture()
		second.reconciler = first.reconciler
		first.resolver.set(first.url, shaA)
		a := first.createTest("same", gitSpec(first.url, "main", "suite"))
		b := second.createTest("same", gitSpec(first.url, "main", "suite"))

		first.reconcile(a)
		first.reconcile(b)

		sourceA, sourceB := first.source(a), first.source(b)
		Expect(sourceA.Revision).To(Equal(shaA))
		Expect(sourceB.Revision).To(Equal(shaA))
		Expect(sourceA.URL).NotTo(Equal(sourceB.URL))
		Expect(sourceA.Digest).To(Equal(sourceB.Digest))
	})
})

var _ = Describe("Reconciler signing", func() {
	It("re-signs offered URLs after the signing key changes", func() {
		f := newReconcilerFixture()
		f.resolver.set(f.url, shaA)
		test := f.createTest("resign", gitSpec(f.url, "main", ""))
		f.reconcile(test)
		before := f.source(test).URL

		f.reconciler.Signer = &Signer{Key: []byte("fedcba9876543210fedcba9876543210"), BaseURL: fetcherBaseURL}
		f.reconcile(test)

		after := f.source(test)
		Expect(after.URL).NotTo(Equal(before))
		Expect(after.URL).To(Equal(f.reconciler.Signer.URL(f.namespace, "resign", shaA)))
		Expect(after.History[0].URL).To(Equal(after.URL))
	})
})

var _ = Describe("Reconciler head replacement", func() {
	It("replaces the offered archive when the same revision is re-prepared with a different digest", func() {
		f := newReconcilerFixture()
		f.resolver.set(f.url, shaA)
		test := f.createTest("redigest", gitSpec(f.url, "main", ""))
		f.reconcile(test)
		good := f.source(test)

		stale := good.DeepCopy()
		stale.Digest = "sha256:" + strings.Repeat("0", 64)
		stale.History[0].Digest = stale.Digest
		stored := &downlinkv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(suiteCtx, client.ObjectKeyFromObject(test), stored)).To(Succeed())
		stored.Status.Source = stale
		Expect(k8sClient.Status().Update(suiteCtx, stored)).To(Succeed())

		f.reconcile(test)

		after := f.source(test)
		Expect(after.Digest).To(Equal(good.Digest))
		Expect(after.History).To(HaveLen(1))
		Expect(after.History[0].Digest).To(Equal(good.Digest))
	})
})

var _ = Describe("Reconciler restart after an archive format change", func() {
	It("records the rebuilt digest when it differs from the one in status", func() {
		f := newReconcilerFixture()
		f.resolver.set(f.url, shaA)
		test := f.createTest("reformat", gitSpec(f.url, "main", ""))
		f.reconcile(test)
		good := f.source(test)

		stale := good.DeepCopy()
		stale.Digest = "sha256:" + strings.Repeat("1", 64)
		stale.History[0].Digest = stale.Digest
		stored := &downlinkv1alpha1.SyntheticTest{}
		Expect(k8sClient.Get(suiteCtx, client.ObjectKeyFromObject(test), stored)).To(Succeed())
		stored.Status.Source = stale
		Expect(k8sClient.Status().Update(suiteCtx, stored)).To(Succeed())

		err := f.reconciler.Reprepare(suiteCtx)
		if err != nil {
			Expect(err.Error()).NotTo(ContainSubstring(f.namespace + "/reformat"))
		}

		after := f.source(test)
		Expect(after.Digest).To(Equal(good.Digest))
		Expect(after.History[0].Digest).To(Equal(good.Digest))
		Expect(f.reconciler.Store.Has(good.Digest)).To(BeTrue())
	})
})
