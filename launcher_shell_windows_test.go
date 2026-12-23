package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func TestLauncherShellSubtitle(t *testing.T) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFilesX86, 0)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		`{7C5A40EF-A0FB-4BFC-874A-C0F2E0B9FA8E}\ByteDance\douyin\douyin.exe`: filepath.Join(dir, `ByteDance\douyin\douyin.exe`),
		`Example.App!Main`: `Example.App!Main`,
		`{bad}\app.exe`:    `{bad}\app.exe`,
	} {
		app := mygo.InstalledApp{Path: `shell:AppsFolder\` + id}
		if got := launcherAppSubtitle(app); got != want {
			t.Errorf("%s 显示为 %q，期望 %q", id, got, want)
		}
	}
}
