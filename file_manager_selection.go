package main

import (
	"encoding/base64"
	"strings"
	"unicode/utf16"
)

// fetchFileManagerSelection 允许测试替换（对齐 ai_suppliers.go 的
// fetchAISupplierModels 先例），默认走平台实现（Finder / 资源管理器）。
var fetchFileManagerSelection = fileManagerSelection

func (a *app) enqueueFileManagerSelection(window uintptr) {
	p := a.plugins["image-compress"]
	if p == nil {
		return
	}
	go func() {
		paths, err := fetchFileManagerSelection(window)
		a.win.Update(func() {
			if a.quitting || a.plugins["image-compress"] != p || !a.settings.ImageCompress.Enabled {
				return
			}
			if err != nil {
				a.notify("读取文件管理器选区失败：" + err.Error())
				return
			}
			if len(paths) > 0 {
				a.openCompressor(paths)
			}
		})
	}()
}

// parseFileManagerSelectionLines 解析换行分隔的路径输出。osascript 与
// PowerShell 的 Write-Output 都是每行一个路径，行尾可能是 \n 或 \r\n，
// 统一 TrimSpace 处理；空输出返回 nil。
func parseFileManagerSelectionLines(out string) []string {
	var paths []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			paths = append(paths, line)
		}
	}
	return paths
}

// powerShellEncodedCommand 把脚本文本转成 powershell.exe -EncodedCommand
// 参数：UTF-16LE 字节流的 base64。用编码命令而不是拼命令行字符串，
// 彻底绕开引号与中文路径的转义问题。
func powerShellEncodedCommand(script string) string {
	units := utf16.Encode([]rune(script))
	buf := make([]byte, len(units)*2)
	for i, u := range units {
		// UTF-16LE：低字节在前。
		buf[i*2] = byte(u)
		buf[i*2+1] = byte(u >> 8)
	}
	return base64.StdEncoding.EncodeToString(buf)
}
