package nginx

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

type Result struct {
	Skipped  bool      `json:"skipped"`
	Command  string    `json:"command"`
	ExitCode int       `json:"exit_code"`
	Stdout   string    `json:"stdout"`
	Stderr   string    `json:"stderr"`
	Duration int64     `json:"duration_ms"`
	At       time.Time `json:"at"`
}
type Runner interface {
	Run(context.Context, string) Result
}
type CommandRunner struct{}
type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	left := 65536 - b.Len()
	if left > 0 {
		if len(p) > left {
			p = p[:left]
		}
		_, _ = b.Buffer.Write(p)
	}
	return n, nil
}
func (CommandRunner) Run(ctx context.Context, command string) Result {
	start := time.Now()
	r := Result{Command: command, ExitCode: -1, At: start}
	parts := strings.Fields(command)
	if len(parts) == 0 || strings.ContainsAny(command, "\n\r;|&><`$\"'") {
		r.Stderr = "命令必须是可执行程序及参数，不支持 Shell 语法"
		return r
	}
	cmd := exec.CommandContext(ctx, parts[0], parts[1:]...)
	var out, errout limitedBuffer
	cmd.Stdout = &out
	cmd.Stderr = &errout
	e := cmd.Run()
	r.Stdout = out.String()
	r.Stderr = errout.String()
	r.Duration = time.Since(start).Milliseconds()
	if e == nil {
		r.ExitCode = 0
	} else {
		var exit *exec.ExitError
		if errors.As(e, &exit) {
			r.ExitCode = exit.ExitCode()
		}
		if r.Stderr == "" {
			r.Stderr = e.Error()
		}
		if ctx.Err() != nil {
			r.Stderr = ctx.Err().Error()
		}
	}
	return r
}
