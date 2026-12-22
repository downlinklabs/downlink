package git

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"time"
)

// Runner runs git with the given arguments in dir.
type Runner interface {
	Run(ctx context.Context, dir string, args ...string) (stdout, stderr []byte, err error)
}

const waitDelay = 5 * time.Second

type execRunner struct {
	env []string
}

// NewExecRunner returns a Runner that executes the git binary with prompts, system config and LFS disabled.
func NewExecRunner(home string) Runner {
	return &execRunner{env: []string{
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_LFS_SKIP_SMUDGE=1",
		"HOME=" + home,
		"PATH=" + os.Getenv("PATH"),
	}}
}

func (r *execRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = r.env
	cmd.WaitDelay = waitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}
