package main

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// 桌面应用的 Shell ID 可能以已知文件夹 GUID 开头。只展开显示文本，启动仍需原始 ID。
func launcherShellSubtitle(id string) string {
	root, rest, ok := strings.Cut(id, `\`)
	if !ok || !strings.HasPrefix(root, "{") {
		return id
	}
	guid, err := windows.GUIDFromString(root)
	if err != nil {
		return id
	}
	dir, err := windows.KnownFolderPath((*windows.KNOWNFOLDERID)(&guid), 0)
	if err != nil {
		return id
	}
	return filepath.Join(dir, rest)
}
