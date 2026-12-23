package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

//go:embed diffui/web
var diffFrontend embed.FS

type DiffWindow struct{}

func (*DiffWindow) Pin(ctx context.Context, pinned bool) {
	mygo.CallerWindow(ctx).SetAlwaysOnTop(pinned)
}

// 格式化时保留数字字面量，避免长订单号经 JavaScript 浮点数转换后丢失差异。
func (*DiffWindow) FormatJSON(text string, sortKeys bool) (string, error) {
	var out bytes.Buffer
	if !sortKeys {
		if err := json.Indent(&out, []byte(strings.TrimSpace(text)), "", "  "); err != nil {
			return "", err
		}
		return out.String(), nil
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return "", fmt.Errorf("JSON 包含多余内容")
	}
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

type diffFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

var diffFiles = mygo.NewEvent[[]diffFile]("diff-files")
var diffTheme = mygo.NewEvent[bool]("diff-light")
var diffError = mygo.NewEvent[string]("diff-error")

// 只接受系统文件管理器选中的路径，不向页面暴露按任意路径读文件的接口。
func readDiffFile(path string) (diffFile, error) {
	name := filepath.Base(path)
	info, err := os.Stat(path)
	if err != nil {
		return diffFile{}, err
	}
	if !info.Mode().IsRegular() {
		return diffFile{}, fmt.Errorf("%s 不是普通文件", name)
	}
	f, err := os.Open(path)
	if err != nil {
		return diffFile{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (5<<20)+1))
	if err != nil {
		return diffFile{}, err
	}
	if len(data) > 5<<20 {
		return diffFile{}, fmt.Errorf("%s 超过 5 MB", name)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return diffFile{}, fmt.Errorf("%s 不是 UTF-8 文本", name)
	}
	return diffFile{name, string(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))}, nil
}

func importDiffSelection(w *mygo.Window, handle uintptr) {
	paths, err := fetchFileManagerSelection(handle)
	var files []diffFile
	if err == nil && len(paths) == 2 {
		for _, path := range paths {
			var file diffFile
			file, err = readDiffFile(path)
			if err != nil {
				break
			}
			files = append(files, file)
		}
	}
	if err != nil {
		err = diffError.Emit(w, err.Error())
	} else if len(files) == 2 {
		err = diffFiles.Emit(w, files)
	}
	if err != nil {
		log.Printf("传递对比文件失败：%v", err)
	}
}

func (a *app) showDiff(fromFinder bool, handle uintptr) {
	mygo.App.Dock.Show()
	if a.diff != nil {
		if a.diff.IsMinimized() {
			a.diff.Restore()
		}
		a.diff.Show()
		a.diff.Focus()
		if fromFinder {
			go importDiffSelection(a.diff, handle)
		}
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "文件对比", URL: fmt.Sprintf("/diffui/web/?light=%t", a.settings.LightTheme),
		Width: 1160, Height: 780, MinWidth: 780, MinHeight: 480, StateKey: "file-diff",
	})
	a.diff = w
	if fromFinder {
		w.Page().OnDidFinishLoad(func() {
			if fromFinder {
				fromFinder = false
				go importDiffSelection(w, handle)
			}
		})
	}
	w.OnClosed(func() {
		a.diff = nil
		if !a.quitting {
			a.hideUnusedDock()
		}
	})
	w.Show()
	w.Focus()
}

func (a *app) hideUnusedDock() {
	if a.diff == nil && (a.chatWeb == nil || !a.chatWeb.IsVisible() && !a.chatWeb.IsMinimized()) && (a.compressor == nil || !a.compressor.open) && !a.win.IsVisible() && !a.win.IsMinimized() {
		mygo.App.Dock.Hide()
	}
}
