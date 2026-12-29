package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ShakePeng/toolbox-plugins/sdk"
)

const (
	logMaxBytes  = 5 << 20
	logLineLimit = 16 << 10
)

type logEntry struct {
	id, line string
	at       time.Time
}

// 所有进程共用一个写入协程，避免热重载时两个进程同时轮转同一文件。
type logStore struct {
	dir         string
	queue       chan logEntry
	done        chan struct{}
	mu          sync.RWMutex
	closed      bool
	dropped     atomic.Uint64
	debugUntil  atomic.Int64
	maintenance sync.Mutex
}

func newLogStore(dir string) *logStore {
	s := &logStore{dir: dir, queue: make(chan logEntry, 512), done: make(chan struct{})}
	go s.run()
	return s
}

func (s *logStore) close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.queue)
	}
	s.mu.Unlock()
	<-s.done
}

func (s *logStore) enqueue(id, line string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return
	}
	select {
	case s.queue <- logEntry{id, line, time.Now()}:
	default:
		s.dropped.Add(1)
	}
}

func (s *logStore) Write(p []byte) (int, error) {
	s.enqueue("", string(p[:min(len(p), logLineLimit)]))
	return len(p), nil
}

type pluginLogWriter struct {
	store     *logStore
	id        string
	buf       []byte
	overflow  bool
	temporary bool
}

func (s *logStore) pluginWriter(id string) io.WriteCloser {
	return &pluginLogWriter{store: s, id: id}
}

// stderr 是字节流，一次写入可能只含半行，也可能含多条记录。
func (w *pluginLogWriter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		part, rest, end := bytes.Cut(p, []byte("\n"))
		if len(part)+len(w.buf) > logLineLimit {
			w.overflow = true
		}
		if !w.overflow {
			w.buf = append(w.buf, part...)
		}
		if end {
			w.flush()
		}
		p = rest
	}
	return n, nil
}

func (w *pluginLogWriter) flush() {
	if w.overflow {
		w.store.enqueue(w.id, "[日志超过 16 KB，已省略]")
	} else if len(w.buf) > 0 {
		if w.temporary && !w.store.debugging() {
			var record struct{ Level string }
			if json.Unmarshal(w.buf, &record) == nil && record.Level == "DEBUG" {
				w.buf = w.buf[:0]
				return
			}
		}
		w.store.enqueue(w.id, string(w.buf))
	}
	w.buf = w.buf[:0]
	w.overflow = false
}

func (w *pluginLogWriter) Close() error { w.flush(); return nil }

func (e logEntry) format() string {
	if e.id == "" {
		return sdk.RedactLog("", strings.TrimSpace(e.line)) + "\n"
	}
	var fields map[string]any
	if json.Unmarshal([]byte(e.line), &fields) != nil || fields == nil {
		fields = map[string]any{"msg": sdk.RedactLog("", e.line), "level": "INFO"}
	} else {
		for key, v := range fields {
			switch value := v.(type) {
			case string:
				fields[key] = sdk.RedactLog(key, value)
			case map[string]any, []any:
				delete(fields, key)
			default:
				if sdk.RedactLog(key, "") != "" {
					fields[key] = "[已隐藏]"
				}
			}
		}
	}
	fields["time"] = e.at.Format(time.RFC3339Nano)
	fields["pluginId"] = e.id
	data, err := json.Marshal(fields)
	if err != nil || len(data) >= logLineLimit {
		return "{\"msg\":\"日志过长或格式异常，已省略\"}\n"
	}
	return string(data) + "\n"
}

func (s *logStore) run() {
	defer close(s.done)
	s.cleanup()
	written := 0
	for e := range s.queue {
		if dropped := s.dropped.Swap(0); dropped > 0 {
			s.append("toolbox.log", fmt.Sprintf("%s 日志队列已满，丢弃 %d 条\n", time.Now().Format(time.DateTime), dropped))
		}
		name := "toolbox.log"
		if e.id != "" {
			if !filepath.IsLocal(e.id) || filepath.Base(e.id) != e.id {
				continue
			}
			name = filepath.Join("plugins", e.id+".log")
		}
		line := e.format()
		s.append(name, line)
		if e.id == "" {
			fmt.Fprint(os.Stderr, line)
		}
		written += len(line)
		if written >= 1<<20 {
			s.cleanup()
			written = 0
		}
	}
}

func (s *logStore) append(name, line string) {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	if err := appendLog(filepath.Join(s.dir, name), line); err != nil {
		fmt.Fprintln(os.Stderr, "写入运行日志失败：", err)
	}
}

func appendLog(path, line string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if info != nil && info.Size()+int64(len(line)) > logMaxBytes {
		if err = os.Rename(path+".1", path+".2"); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err = os.Rename(path, path+".1"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

var managedLogName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}\.log(\.[12])?$`)

// 只管理宿主及插件日志，不清理同目录的其他诊断文件。
type managedLog struct {
	path string
	info os.FileInfo
}

func (s *logStore) files() ([]managedLog, error) {
	var files []managedLog
	for _, dir := range []string{s.dir, filepath.Join(s.dir, "plugins")} {
		if dir != s.dir {
			info, err := os.Lstat(dir)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !info.IsDir() {
				continue
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, entry := range entries {
			name := entry.Name()
			if !managedLogName.MatchString(name) || dir == s.dir && !strings.HasPrefix(name, "toolbox.log") {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return nil, err
			}
			if info.Mode().IsRegular() {
				files = append(files, managedLog{filepath.Join(dir, name), info})
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].info.ModTime().After(files[j].info.ModTime()) })
	return files, nil
}

func (s *logStore) cleanup() {
	s.maintenance.Lock()
	defer s.maintenance.Unlock()
	files, err := s.files()
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取日志目录失败：", err)
		return
	}
	var size int64
	for _, f := range files {
		size += f.info.Size()
		if size > 100<<20 || time.Since(f.info.ModTime()) > 7*24*time.Hour {
			if err := os.Remove(f.path); err != nil {
				fmt.Fprintln(os.Stderr, "清理过期日志失败：", err)
			}
		}
	}
}
