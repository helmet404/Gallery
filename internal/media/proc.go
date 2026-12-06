package media

import (
	"bytes"
	"context"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

func newCmd(ctx context.Context, bin string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	return cmd
}

func reniceProc(pid int) { _ = syscall.Setpriority(syscall.PRIO_PROCESS, pid, 10) }

// limitedBuf keeps only the tail of what is written (for error messages).
type limitedBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *limitedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf.Write(p)
	if l.buf.Len() > 4096 {
		b := l.buf.Bytes()
		l.buf.Reset()
		l.buf.Write(b[len(b)-2048:])
	}
	return len(p), nil
}

func (l *limitedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}
