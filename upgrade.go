package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"toolbox/internal/store"
)

// 2.x 始终提供这九项工具，安装和开关分离。截图与贴图来自同一个包。
func legacyTools() []string {
	return []string{"web-search", "vscode", "trae", "fork", "file-diff", "ai-chat", "image-compress", "translate", "screenshot"}
}

func backupLegacy(path string, data []byte) error {
	// 备份可能含明文凭据。独占创建，保留之前的备份和原始 JSON 字节。
	f, err := os.CreateTemp(filepath.Dir(path), "config.v2-*.bak")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}

const upgradeBusy = "@upgrade"

func (a *app) recordRestored() {
	pending := a.settings.PendingPlugins
	n := len(pending)
	a.settings.PendingPlugins = slices.DeleteFunc(pending, func(id string) bool {
		_, ok := a.storePage.installed[id]
		return ok
	})
	if len(a.settings.PendingPlugins) != n {
		if err := a.persist(); err != nil {
			log.Printf("保存插件恢复进度失败：%v", err)
			a.notify("恢复进度保存失败，请检查配置目录")
		}
	}
}

func (a *app) resumeUpgrade(refresh bool) {
	page := &a.storePage
	if !page.ready || a.storeBusy != "" || a.loadErr != "" {
		return
	}
	a.recordRestored()
	if len(a.settings.PendingPlugins) == 0 {
		return
	}
	a.storeBusy = upgradeBusy
	pending := slices.Clone(a.settings.PendingPlugins)
	m, ctx := page.manager, page.ctx
	go func() {
		// 无法联网时不能让整批恢复一直占用商店操作。
		attempt, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		states, err := restoreLegacyTools(attempt, m, pending, refresh)
		if err != nil {
			log.Printf("恢复旧版插件：%v", err)
		}
		a.win.Update(func() {
			if a.quitting {
				return
			}
			a.storeBusy = ""
			for id, state := range states {
				page.installed[id] = state
			}
			a.recordRestored()
			a.syncPlugins()
			if a.section == "store" {
				a.loadStore(page, false)
			}
			if len(a.settings.PendingPlugins) > 0 {
				a.notify("部分插件待恢复，请在插件商店重试")
			} else {
				a.notify("2.x 插件已恢复")
			}
		})
	}()
}

// 一次只安装缺失的官方插件。断网时保留本机索引，失败项留给下次启动。
func restoreLegacyTools(ctx context.Context, m store.Manager, pending []string, refresh bool) (map[string]store.State, error) {
	restored := map[string]store.State{}
	var catalog store.Catalog
	f, err := os.Open(filepath.Join(m.Dir, "index.json"))
	if err == nil {
		catalog, err = store.Read(f)
		err = errors.Join(err, f.Close())
	}
	if refresh || err != nil {
		if remote, e := m.Refresh(ctx); e == nil {
			catalog = remote
		} else if err != nil {
			return restored, errors.Join(err, e)
		} else {
			log.Printf("刷新失败，使用离线索引：%v", e)
		}
	}
	var failures []error
	for _, id := range legacyTools() {
		if !slices.Contains(pending, id) {
			continue
		}
		if ctx.Err() != nil {
			return restored, ctx.Err()
		}
		i := slices.IndexFunc(catalog.Plugins, func(p store.Plugin) bool { return p.ID == id })
		if i < 0 {
			failures = append(failures, fmt.Errorf("索引缺少 %s", id))
			continue
		}
		state, e := m.Install(ctx, catalog.Plugins[i], store.State{})
		if e != nil {
			failures = append(failures, fmt.Errorf("%s：%w", id, e))
			continue
		}
		restored[id] = state
	}
	return restored, errors.Join(failures...)
}
