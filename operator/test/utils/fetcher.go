package utils

import (
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	argoVersion = "v3.7.14"
	argoURLTmpl = "https://github.com/argoproj/argo-workflows/releases/download/%s/install.yaml"

	GitFixtureNamespace = "gitfixture"
	GitFixtureImage     = "downlink-e2e/gitserver:dev"
	GitFixtureBaseURL   = "http://gitserver.gitfixture.svc"
	RunnerStandInImage  = "busybox:1.36"
)

// InstallArgo installs Argo Workflows into the argo namespace and waits for its controller.
func InstallArgo() error {
	_, err := Run(exec.Command("kubectl", "create", "ns", "argo"))
	if err != nil && !strings.Contains(err.Error(), "AlreadyExists") {
		return err
	}
	url := fmt.Sprintf(argoURLTmpl, argoVersion)
	if _, err := Run(exec.Command("kubectl", "apply", "--server-side", "-n", "argo", "-f", url)); err != nil {
		return err
	}
	_, err = Run(exec.Command("kubectl", "-n", "argo", "rollout", "status", "deploy/workflow-controller", "--timeout=5m"))
	return err
}

// BuildAndLoadImage builds an image from a Dockerfile relative to the repository root and loads it into kind.
func BuildAndLoadImage(image, dockerfile, context string) error {
	dir, err := GetProjectDir()
	if err != nil {
		return err
	}
	cmd := exec.Command("docker", "build", "-t", image, "-f", dockerfile, context)
	cmd.Dir = dir + "/.."
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("docker build %s: %w: %s", image, err, output)
	}
	return LoadImageToKindClusterWithName(image)
}

// PullAndLoadImage pulls a public image and loads it into kind.
func PullAndLoadImage(image string) error {
	if _, err := Run(exec.Command("docker", "pull", image)); err != nil {
		return err
	}
	return LoadImageToKindClusterWithName(image)
}

// DeployGitFixture deploys the in-cluster git server used as a public git host.
func DeployGitFixture() error {
	if err := BuildAndLoadImage(GitFixtureImage, "operator/test/e2e/testdata/gitserver/Dockerfile",
		"operator/test/e2e/testdata/gitserver"); err != nil {
		return err
	}
	if _, err := Run(exec.Command("kubectl", "apply", "-f", "test/e2e/testdata/gitserver/gitserver.yaml")); err != nil {
		return err
	}
	_, err := Run(exec.Command("kubectl", "-n", GitFixtureNamespace, "rollout", "status", "deploy/gitserver",
		"--timeout=2m"))
	return err
}

// SeedGitFixture commits files ("path=content") to a fixture repository and returns the new HEAD.
func SeedGitFixture(repo string, files ...string) (string, error) {
	args := append([]string{"-n", GitFixtureNamespace, "exec", "deploy/gitserver", "--", "/seed.sh", repo}, files...)
	out, err := Run(exec.Command("kubectl", args...))
	return strings.TrimSpace(out), err
}

// TagGitFixture creates an annotated tag at main and returns the commit it points to.
func TagGitFixture(repo, tag string) (string, error) {
	out, err := Run(exec.Command("kubectl", "-n", GitFixtureNamespace, "exec", "deploy/gitserver", "--",
		"/seed.sh", repo, "--tag", tag))
	return strings.TrimSpace(out), err
}

// WaitForCondition blocks until a namespaced object's condition has the given status.
func WaitForCondition(kind, namespace, name, condition, status string, timeout time.Duration) error {
	_, err := Run(exec.Command("kubectl", "-n", namespace, "wait", kind+"/"+name,
		fmt.Sprintf("--for=condition=%s=%s", condition, status), fmt.Sprintf("--timeout=%s", timeout)))
	return err
}

// JSONPath returns a field of a namespaced object.
func JSONPath(kind, namespace, name, path string) (string, error) {
	out, err := Run(exec.Command("kubectl", "-n", namespace, "get", kind, name, "-o", "jsonpath="+path))
	return strings.TrimSpace(out), err
}
