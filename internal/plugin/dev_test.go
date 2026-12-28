package plugin

import (
	"context"
	"github.com/ShakePeng/toolbox-plugins/sdk"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDevEnableDisable(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("example-1234567890123456789", "")
	write("example.json", `{"id":"example","keyword":"example","name":"示例","entry":"example-1234567890123456789","apiVersion":1}`)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	changes := make(chan int, 10)
	done := make(chan error, 1)
	go func() { done <- WatchDev(ctx, dir, func(list []sdk.Manifest) { changes <- len(list) }) }()
	wait := func(want int) {
		t.Helper()
		for {
			select {
			case got := <-changes:
				if got == want {
					return
				}
			case err := <-done:
				t.Fatal("监听意外停止", err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	wait(1)
	write("example.disabled", "")
	wait(0)
	if err := os.Remove(filepath.Join(dir, "example.disabled")); err != nil {
		t.Fatal(err)
	}
	wait(1)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
