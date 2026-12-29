package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type logRecord struct {
	at                                 time.Time
	order                              int
	source, level, trace, message, raw string
}

func parseLogRecord(source, line string) logRecord {
	r := logRecord{source: source, level: "INFO", message: line, raw: line}
	if source != "" {
		var data struct {
			Time                time.Time
			Level, TraceID, Msg string
		}
		if json.Unmarshal([]byte(line), &data) == nil {
			r.at, r.trace, r.message = data.Time, data.TraceID, data.Msg
			if data.Level != "" {
				r.level = strings.ToUpper(data.Level)
			}
		}
		return r
	}
	if len(line) >= 19 {
		end := 19
		if len(line) >= 26 && line[19] == '.' {
			end = 26
		}
		if at, err := time.ParseInLocation("2006/01/02 15:04:05", line[:end], time.Local); err == nil {
			r.at = at
			r.message = strings.TrimSpace(line[end:])
			// 旧日志只精确到秒，调用链内的返回排在同秒插件事件之后。
			if end == 19 && strings.HasPrefix(r.message, "插件返回 ") {
				r.at = r.at.Add(time.Second - time.Nanosecond)
			}
		}
	}
	for _, field := range strings.Fields(line) {
		if id, ok := strings.CutPrefix(field, "traceId="); ok {
			r.trace = id
		}
		if result, ok := strings.CutPrefix(field, "result="); ok && result != "ok" {
			r.level = "ERROR"
		}
	}
	if strings.Contains(line, "失败") {
		r.level = "ERROR"
	} else if strings.Contains(line, "日志队列已满") {
		r.level = "WARN"
	}
	return r
}

type logQuery struct{ keyword, level, source, trace string }
type logResult struct {
	rows           []logRecord
	sources        []string
	bytes, history int64
	count          int
}

func (s *logStore) query(q logQuery) (logResult, error) {
	var out logResult
	files, err := s.files()
	if err != nil {
		return out, err
	}
	out.sources = []string{"全部来源", "宿主"}
	keyword := strings.ToLower(strings.TrimSpace(q.keyword))
	// 分批截取，避免把整个日志目录驻留在内存。
	trim := func() {
		slices.SortStableFunc(out.rows, func(a, b logRecord) int {
			if a.at.Equal(b.at) {
				return b.order - a.order
			}
			return b.at.Compare(a.at)
		})
		if len(out.rows) > 300 {
			clear(out.rows[300:])
			out.rows = out.rows[:300]
		}
	}
	slices.Reverse(files)
	for _, file := range files {
		out.bytes += file.info.Size()
		if !strings.HasSuffix(file.path, ".log") {
			out.history += file.info.Size()
		}
		source := ""
		if filepath.Dir(file.path) != s.dir {
			source, _, _ = strings.Cut(file.info.Name(), ".log")
			if !slices.Contains(out.sources, source) {
				out.sources = append(out.sources, source)
			}
		}
		if q.source != "" && q.source != source && !(q.source == "宿主" && source == "") {
			continue
		}
		f, err := os.Open(file.path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return out, err
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := scanner.Text()
			if keyword != "" && !strings.Contains(strings.ToLower(line), keyword) || q.trace != "" && !strings.Contains(line, q.trace) {
				continue
			}
			r := parseLogRecord(source, line)
			if q.level != "" && q.level != r.level || q.trace != "" && q.trace != r.trace {
				continue
			}
			out.count++
			r.order = out.count
			out.rows = append(out.rows, r)
			if len(out.rows) >= 1000 {
				trim()
			}
		}
		f.Close()
		if err := scanner.Err(); err != nil {
			return out, fmt.Errorf("读取 %s：%w", file.info.Name(), err)
		}
	}
	trim()
	slices.Sort(out.sources[2:])
	return out, nil
}
