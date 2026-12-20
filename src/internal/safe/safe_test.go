package safe

import (
	"bytes"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
)

// Do 遇到 panic 只记日志（带调用栈），不往外抛。
func TestDoRecoversAndLogsStack(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	done := false
	Do("测试动作", func() {
		done = true
		panic("炸了")
	})
	if !done {
		t.Fatal("panic 之前的代码应该已经跑过")
	}
	out := buf.String()
	if !strings.Contains(out, "panic 已拦截（测试动作）: 炸了") {
		t.Fatalf("日志里没有拦截记录: %q", out)
	}
	if !strings.Contains(out, "goroutine ") || !strings.Contains(out, "safe_test.go") {
		t.Fatalf("日志里没有调用栈: %q", out)
	}
}

// Go 在一个 goroutine 里 panic，进程/测试照常继续，后面的 goroutine 也能跑。
func TestGoKeepsRunningAfterPanic(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(2)
	Go("会炸的", func() {
		defer wg.Done()
		panic("goroutine 炸了")
	})
	Go("正常的", func() {
		defer wg.Done()
		time.Sleep(10 * time.Millisecond)
	})
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("panic 之后其它 goroutine 没跑完（不应该被带崩）")
	}
}
