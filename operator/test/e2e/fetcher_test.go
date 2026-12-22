package e2e

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/downlinklabs/downlink/operator/test/utils"
)

const (
	fetcherImage      = "example.com/downlink-fetcher:v0.0.1"
	fetcherNamespace  = "downlink-e2e-fetcher"
	fetcherDeployment = "synthetics-operator-fetcher"
	fixtureRepo       = "tests"
)

func kubectlApply(manifest string) {
	cmd := exec.Command("kubectl", "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(manifest)
	_, err := utils.Run(cmd)
	Expect(err).NotTo(HaveOccurred())
}

func gitSyntheticTest(name, url, ref, path string) string {
	return fmt.Sprintf(`apiVersion: downlinklabs.io/v1alpha1
kind: SyntheticTest
metadata:
  name: %s
  namespace: %s
spec:
  schedule: "0 0 1 1 *"
  entrypoint: run
  container:
    name: runner
    image: %s
    imagePullPolicy: IfNotPresent
    command: ["sh", "-c", "ls -R /app/tests && test -f /app/tests/PASS -o -f /app/tests/single.spec.ts"]
  source:
    git:
      url: %q
      ref: %q
      path: %q
`, name, fetcherNamespace, utils.RunnerStandInImage, url, ref, path)
}

func waitSourceReady(name string) {
	Expect(utils.WaitForCondition("synthetictest", fetcherNamespace, name, "SourceReady", "True", 3*time.Minute)).
		To(Succeed())
}

func submitFromCron(name string) string {
	var raw string
	Eventually(func() error {
		var err error
		raw, err = utils.Run(exec.Command("kubectl", "-n", fetcherNamespace, "get", "cronworkflow", name, "-o", "json"))
		return err
	}, time.Minute, 2*time.Second).Should(Succeed())
	return submitFromCronJSON(name, raw)
}

func submitFromCronJSON(name, raw string) string {
	var cron struct {
		Spec struct {
			WorkflowMetadata map[string]any `json:"workflowMetadata"`
			WorkflowSpec     map[string]any `json:"workflowSpec"`
		} `json:"spec"`
	}
	Expect(json.Unmarshal([]byte(raw), &cron)).To(Succeed())
	metadata := cron.Spec.WorkflowMetadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["generateName"] = name + "-"
	metadata["namespace"] = fetcherNamespace
	manifest, err := json.Marshal(map[string]any{
		"apiVersion": "argoproj.io/v1alpha1",
		"kind":       "Workflow",
		"metadata":   metadata,
		"spec":       cron.Spec.WorkflowSpec,
	})
	Expect(err).NotTo(HaveOccurred())
	cmd := exec.Command("kubectl", "create", "-o", "jsonpath={.metadata.name}", "-f", "-")
	cmd.Stdin = strings.NewReader(string(manifest))
	out, err := utils.Run(cmd)
	Expect(err).NotTo(HaveOccurred())
	return strings.TrimSpace(out)
}

func runStatus(workflow string) (phase, sourceType, revision string) {
	Eventually(func(g Gomega) {
		var err error
		phase, err = utils.JSONPath("synthetictestrun", fetcherNamespace, workflow, "{.status.phase}")
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(phase).To(BeElementOf("Succeeded", "Failed", "SourceFetchFailed"))
	}).Should(Succeed())
	sourceType, _ = utils.JSONPath("synthetictestrun", fetcherNamespace, workflow, "{.status.source.type}")
	revision, _ = utils.JSONPath("synthetictestrun", fetcherNamespace, workflow, "{.status.source.revision}")
	return phase, sourceType, revision
}

func runLogs(workflow string) string {
	out, _ := utils.Run(exec.Command("kubectl", "-n", fetcherNamespace, "logs", "-l",
		"workflows.argoproj.io/workflow="+workflow, "-c", "main"))
	return out
}

func fetcherMetric(name string) float64 {
	out, err := utils.Run(exec.Command("kubectl", "-n", namespace, "exec", "deploy/"+fetcherDeployment, "--",
		"wget", "-qO-", "http://localhost:8081/metrics"))
	Expect(err).NotTo(HaveOccurred())
	total := 0.0
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, name) {
			continue
		}
		fields := strings.Fields(line)
		var value float64
		_, _ = fmt.Sscan(fields[len(fields)-1], &value)
		total += value
	}
	return total
}

var _ = Describe("Fetcher", Ordered, func() {
	SetDefaultEventuallyTimeout(3 * time.Minute)
	SetDefaultEventuallyPollingInterval(2 * time.Second)

	BeforeAll(func() {
		By("installing Argo Workflows")
		Expect(utils.InstallArgo()).To(Succeed())

		By("building and loading the fetcher and git fixture images")
		Expect(utils.BuildAndLoadImage(fetcherImage, "fetcher/Dockerfile", ".")).To(Succeed())
		Expect(utils.DeployGitFixture()).To(Succeed())

		By("deploying the operator and fetcher")
		_, err := utils.Run(exec.Command("make", "install"))
		Expect(err).NotTo(HaveOccurred())
		_, err = utils.Run(exec.Command("make", "deploy",
			fmt.Sprintf("IMG=%s", projectImage), fmt.Sprintf("FETCHER_IMG=%s", fetcherImage)))
		Expect(err).NotTo(HaveOccurred())
		_, err = utils.Run(exec.Command("kubectl", "-n", namespace, "patch", "deploy", fetcherDeployment, "--type=json",
			"-p", `[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--poll-interval=10s"}]`))
		Expect(err).NotTo(HaveOccurred())
		_, err = utils.Run(exec.Command("kubectl", "-n", namespace, "rollout", "status", "deploy/"+fetcherDeployment,
			"--timeout=3m"))
		Expect(err).NotTo(HaveOccurred())

		_, err = utils.Run(exec.Command("kubectl", "create", "ns", fetcherNamespace))
		Expect(err).NotTo(HaveOccurred())
	})

	It("runs a public git source through the fetcher", func() {
		head, err := utils.SeedGitFixture(fixtureRepo, "suite/PASS=ok", "suite/a.spec.ts=test", "other/PASS=ok",
			"single.spec.ts=x")
		Expect(err).NotTo(HaveOccurred())
		url := utils.GitFixtureBaseURL + "/" + fixtureRepo + ".git"

		cases := map[string]struct{ path, expectListed, expectAbsent string }{
			"us1-dir":  {"suite", "a.spec.ts", "other"},
			"us1-file": {"single.spec.ts", "single.spec.ts", "a.spec.ts"},
			"us1-root": {"", "other", ""},
		}
		for name, tc := range cases {
			By("running " + name)
			kubectlApply(gitSyntheticTest(name, url, "main", tc.path))
			waitSourceReady(name)

			workflow := submitFromCron(name)
			phase, sourceType, revision := runStatus(workflow)
			Expect(phase).To(Equal("Succeeded"))
			Expect(sourceType).To(Equal("git"))
			Expect(revision).To(Equal(head))
			logs := runLogs(workflow)
			Expect(logs).To(ContainSubstring(tc.expectListed))
			if tc.expectAbsent != "" {
				Expect(logs).NotTo(ContainSubstring(tc.expectAbsent))
			}
		}
	})

	It("pins runs and follows the branch", func() {
		url := utils.GitFixtureBaseURL + "/" + fixtureRepo + ".git"
		first, err := utils.SeedGitFixture(fixtureRepo, "suite/PASS=one")
		Expect(err).NotTo(HaveOccurred())
		kubectlApply(gitSyntheticTest("us2-branch", url, "main", "suite"))
		Eventually(func() (string, error) {
			return utils.JSONPath("synthetictest", fetcherNamespace, "us2-branch", "{.status.source.revision}")
		}).Should(Equal(first))
		cronBefore, err := utils.Run(exec.Command("kubectl", "-n", fetcherNamespace, "get", "cronworkflow", "us2-branch",
			"-o", "json"))
		Expect(err).NotTo(HaveOccurred())

		second, err := utils.SeedGitFixture(fixtureRepo, "suite/PASS=two")
		Expect(err).NotTo(HaveOccurred())
		Eventually(func() (string, error) {
			return utils.JSONPath("synthetictest", fetcherNamespace, "us2-branch", "{.status.source.revision}")
		}).Should(Equal(second))
		Eventually(func() (string, error) {
			return utils.JSONPath("cronworkflow", fetcherNamespace, "us2-branch",
				`{.spec.workflowMetadata.annotations.downlinklabs\.io/source-revision}`)
		}).Should(Equal(second))

		By("a run created from the schedule as it was before the push still runs the earlier commit")
		_, _, revision := runStatus(submitFromCronJSON("us2-branch", cronBefore))
		Expect(revision).To(Equal(first))
		_, _, revision = runStatus(submitFromCron("us2-branch"))
		Expect(revision).To(Equal(second))

		By("an annotated tag records the commit it points at")
		tagged, err := utils.TagGitFixture(fixtureRepo, "e2e-v1")
		Expect(err).NotTo(HaveOccurred())
		kubectlApply(gitSyntheticTest("us2-tag", url, "e2e-v1", "suite"))
		waitSourceReady("us2-tag")
		_, _, revision = runStatus(submitFromCron("us2-tag"))
		Expect(revision).To(Equal(tagged))
	})

	It("reports pull failures and keeps last good", func() {
		url := utils.GitFixtureBaseURL + "/" + fixtureRepo + ".git"
		good, err := utils.SeedGitFixture(fixtureRepo, "suite/PASS=good")
		Expect(err).NotTo(HaveOccurred())
		kubectlApply(gitSyntheticTest("us3-last-good", url, "main", "suite"))
		Eventually(func() (string, error) {
			return utils.JSONPath("synthetictest", fetcherNamespace, "us3-last-good", "{.status.source.revision}")
		}).Should(Equal(good))

		By("the git host becomes unreachable: SourceReady=False, runs continue on the last good commit")
		_, err = utils.Run(exec.Command("kubectl", "-n", utils.GitFixtureNamespace, "delete", "svc", "gitserver"))
		Expect(err).NotTo(HaveOccurred())
		Expect(utils.WaitForCondition("synthetictest", fetcherNamespace, "us3-last-good", "SourceReady", "False",
			time.Minute)).To(Succeed())
		reason, _ := utils.JSONPath("synthetictest", fetcherNamespace, "us3-last-good",
			`{.status.conditions[?(@.type=="SourceReady")].reason}`)
		Expect(reason).To(Equal("Unreachable"))
		message, _ := utils.JSONPath("synthetictest", fetcherNamespace, "us3-last-good",
			`{.status.conditions[?(@.type=="SourceReady")].message}`)
		Expect(message).To(ContainSubstring("still serving last good revision " + good[:12]))
		phase, _, revision := runStatus(submitFromCron("us3-last-good"))
		Expect(phase).To(Equal("Succeeded"))
		Expect(revision).To(Equal(good))

		By("the host comes back: SourceReady=True")
		_, err = utils.Run(exec.Command("kubectl", "apply", "-f", "test/e2e/testdata/gitserver/gitserver.yaml"))
		Expect(err).NotTo(HaveOccurred())
		waitSourceReady("us3-last-good")

		By("an edited declaration that fails is not scheduled")
		kubectlApply(gitSyntheticTest("us3-last-good", url, "no-such-branch", "suite"))
		Eventually(func() (string, error) {
			return utils.JSONPath("synthetictest", fetcherNamespace, "us3-last-good",
				`{.status.conditions[?(@.type=="SourceReady")].reason}`)
		}).Should(Equal("NotFound"))
		Eventually(func() error {
			_, err := utils.Run(exec.Command("kubectl", "-n", fetcherNamespace, "get", "cronworkflow", "us3-last-good"))
			return err
		}).ShouldNot(Succeed())

		for name, tc := range map[string]struct{ url, path, reason string }{
			"us3-path":    {url, "nope", "NotFound"},
			"us3-nohost":  {"http://nope.invalid/x.git", "", "Unreachable"},
			"us3-timeout": {utils.GitFixtureBaseURL + "/hang/x.git", "", "Timeout"},
		} {
			By(name + " is reported as " + tc.reason)
			kubectlApply(gitSyntheticTest(name, tc.url, "main", tc.path))
			Eventually(func() (string, error) {
				return utils.JSONPath("synthetictest", fetcherNamespace, name,
					`{.status.conditions[?(@.type=="SourceReady")].reason}`)
			}, 5*time.Minute).Should(Equal(tc.reason))
			_, err := utils.Run(exec.Command("kubectl", "-n", fetcherNamespace, "get", "cronworkflow", name))
			Expect(err).To(HaveOccurred())
		}
	})

	It("classifies download failures and recovers after restart", func() {
		url := utils.GitFixtureBaseURL + "/" + fixtureRepo + ".git"
		head, err := utils.SeedGitFixture(fixtureRepo, "suite/PASS=us4")
		Expect(err).NotTo(HaveOccurred())
		kubectlApply(gitSyntheticTest("us4-outage", url, "main", "suite"))
		Eventually(func() (string, error) {
			return utils.JSONPath("synthetictest", fetcherNamespace, "us4-outage", "{.status.source.revision}")
		}).Should(Equal(head))

		By("runs fail as SourceFetchFailed/Unreachable while the fetcher is down")
		_, err = utils.Run(exec.Command("kubectl", "-n", namespace, "scale", "deploy", fetcherDeployment, "--replicas=0"))
		Expect(err).NotTo(HaveOccurred())
		_, err = utils.Run(exec.Command("kubectl", "-n", namespace, "wait", "--for=delete", "pod", "-l",
			"app.kubernetes.io/component=fetcher", "--timeout=2m"))
		Expect(err).NotTo(HaveOccurred())
		workflow := submitFromCron("us4-outage")
		phase, sourceType, revision := runStatus(workflow)
		Expect(phase).To(Equal("SourceFetchFailed"))
		Expect(sourceType).To(Equal("git"))
		Expect(revision).To(BeEmpty())
		reason, _ := utils.JSONPath("synthetictestrun", fetcherNamespace, workflow, "{.status.fetchFailure.reason}")
		Expect(reason).To(Equal("Unreachable"))

		By("after a restart with an empty cache, runs succeed on the same commit")
		_, err = utils.Run(exec.Command("kubectl", "-n", namespace, "scale", "deploy", fetcherDeployment, "--replicas=1"))
		Expect(err).NotTo(HaveOccurred())
		_, err = utils.Run(exec.Command("kubectl", "-n", namespace, "rollout", "status", "deploy/"+fetcherDeployment,
			"--timeout=3m"))
		Expect(err).NotTo(HaveOccurred())
		Eventually(func(g Gomega) {
			phase, _, revision := runStatus(submitFromCron("us4-outage"))
			g.Expect(phase).To(Equal("Succeeded"))
			g.Expect(revision).To(Equal(head))
		}, 5*time.Minute, 10*time.Second).Should(Succeed())
	})

	It("shares checks and pulls across tests", func() {
		repo := "shared"
		_, err := utils.SeedGitFixture(repo, "p0/PASS=ok", "p1/PASS=ok", "p2/PASS=ok", "p3/PASS=ok", "p4/PASS=ok",
			"p5/PASS=ok", "p6/PASS=ok", "p7/PASS=ok", "p8/PASS=ok", "p9/PASS=ok")
		Expect(err).NotTo(HaveOccurred())
		url := utils.GitFixtureBaseURL + "/" + repo + ".git"
		started := time.Now()
		checksBefore := fetcherMetric(`downlink_fetcher_checks_total{`)
		pullsBefore := fetcherMetric(`downlink_fetcher_pulls_total{outcome="success"`)

		for i := range 10 {
			kubectlApply(gitSyntheticTest(fmt.Sprintf("us5-%d", i), url, "main", fmt.Sprintf("p%d", i)))
		}
		for i := range 10 {
			waitSourceReady(fmt.Sprintf("us5-%d", i))
		}
		time.Sleep(30 * time.Second)
		pushed, err := utils.SeedGitFixture(repo, "p0/PASS=changed")
		Expect(err).NotTo(HaveOccurred())
		for i := range 10 {
			Eventually(func() (string, error) {
				return utils.JSONPath("synthetictest", fetcherNamespace, fmt.Sprintf("us5-%d", i), "{.status.source.revision}")
			}).Should(Equal(pushed))
		}

		checks := fetcherMetric(`downlink_fetcher_checks_total{`) - checksBefore
		pulls := fetcherMetric(`downlink_fetcher_pulls_total{outcome="success"`) - pullsBefore
		polls := time.Since(started) / (10 * time.Second)
		Expect(checks).To(BeNumerically("<=", float64(polls)+3),
			"about one check per 10s poll for all ten tests together, not one per test")
		Expect(pulls).To(BeNumerically("==", 2), "the initial commit and the pushed one")
	})

	It("refuses downloads from other namespaces", func() {
		url := utils.GitFixtureBaseURL + "/" + fixtureRepo + ".git"
		kubectlApply(gitSyntheticTest("us6-owner", url, "main", "suite"))
		waitSourceReady("us6-owner")
		signed, err := utils.JSONPath("synthetictest", fetcherNamespace, "us6-owner", "{.status.source.url}")
		Expect(err).NotTo(HaveOccurred())
		base, token, _ := strings.Cut(signed, "?token=")
		repathed := strings.Replace(base, "/"+fetcherNamespace+"/", "/other-ns/", 1) + "?token=" + token

		_, _ = utils.Run(exec.Command("kubectl", "create", "ns", "downlink-e2e-intruder"))
		DeferCleanup(func() {
			_, _ = utils.Run(exec.Command("kubectl", "delete", "ns", "downlink-e2e-intruder", "--wait=false"))
		})
		script := fmt.Sprintf(`for u in %q %q %q; do wget -q -S -O /dev/null "$u" 2>&1 | grep -m1 HTTP/; done`,
			base, base+"?token=AAAA", repathed)
		_, err = utils.Run(exec.Command("kubectl", "-n", "downlink-e2e-intruder", "run", "intruder",
			"--restart=Never", "--image="+utils.RunnerStandInImage, "--image-pull-policy=IfNotPresent", "--",
			"sh", "-c", script))
		Expect(err).NotTo(HaveOccurred())
		_, err = utils.Run(exec.Command("kubectl", "-n", "downlink-e2e-intruder", "wait", "pod/intruder",
			"--for=jsonpath={.status.phase}=Succeeded", "--timeout=2m"))
		Expect(err).NotTo(HaveOccurred())
		out, err := utils.Run(exec.Command("kubectl", "-n", "downlink-e2e-intruder", "logs", "intruder"))
		Expect(err).NotTo(HaveOccurred(), out)
		Expect(strings.Count(out, "403")).To(Equal(3), out)
		Expect(out).NotTo(ContainSubstring("200"))
	})

	AfterAll(func() {
		_, _ = utils.Run(exec.Command("kubectl", "delete", "ns", fetcherNamespace, "--wait=false"))
		_, _ = utils.Run(exec.Command("make", "undeploy", "ignore-not-found=true"))
		_, _ = utils.Run(exec.Command("make", "uninstall", "ignore-not-found=true"))
	})

	AfterEach(func() {
		if !CurrentSpecReport().Failed() {
			return
		}
		for _, args := range [][]string{
			{"-n", namespace, "logs", "deploy/" + fetcherDeployment, "--tail=200"},
			{"-n", namespace, "logs", "deploy/synthetics-operator-controller-manager", "--tail=200"},
			{"-n", fetcherNamespace, "get", "synthetictests,cronworkflows,workflows,synthetictestruns", "-o", "yaml"},
		} {
			out, _ := utils.Run(exec.Command("kubectl", args...))
			_, _ = fmt.Fprintf(GinkgoWriter, "kubectl %s:\n%s\n", strings.Join(args, " "), out)
		}
	})
})
