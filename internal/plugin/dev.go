package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ShakePeng/toolbox-plugins/sdk"
	"github.com/fsnotify/fsnotify"
)

// 开发目录只监听直接子级的描述文件，二进制只允许来自同目录的本机构建。
func readManifest(dir, name string) (sdk.Manifest, error) {
	var m sdk.Manifest
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	if err = m.Validate(); err != nil {
		return m, err
	}
	if (name != m.ID+".json" && name != m.ID+".dev.json") || !m.ValidEntry() {
		return m, fmt.Errorf("插件目录与描述不匹配")
	}
	m.Entry = filepath.Join(dir, m.Entry)
	info, err := os.Lstat(m.Entry)
	if err != nil {
		return m, err
	}
	if !info.Mode().IsRegular() {
		return m, fmt.Errorf("插件入口必须为普通文件")
	}
	return m, nil
}

func WatchDev(ctx context.Context, dir string, apply func([]sdk.Manifest)) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer watcher.Close()
	if err = watcher.Add(dir); err != nil {
		return err
	}
	scan := func() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			log.Printf("读取开发插件目录：%v", err)
			return
		}
		active := map[string]sdk.Manifest{}
		disabled := map[string]bool{}
		for _, f := range entries {
			if id, ok := strings.CutSuffix(f.Name(), ".disabled"); ok {
				disabled[id+".json"] = true
			}
		}
		for _, f := range entries {
			if disabled[f.Name()] || !strings.HasSuffix(f.Name(), ".json") || !f.Type().IsRegular() {
				continue
			}
			m, err := readManifest(dir, f.Name())
			if err != nil {
				log.Printf("读取插件 %s：%v", f.Name(), err)
				continue
			}
			// 同 ID 的临时联调版本优先。退出监听后自动恢复本地安装版。
			if _, exists := active[m.ID]; !exists || strings.HasSuffix(f.Name(), ".dev.json") {
				active[m.ID] = m
			}
		}
		list := make([]sdk.Manifest, 0, len(active))
		for _, m := range active {
			list = append(list, m)
		}
		slices.SortFunc(list, func(a, b sdk.Manifest) int { return strings.Compare(a.ID, b.ID) })
		apply(list)
	}
	scan()
	for {
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			if strings.HasSuffix(e.Name, ".json") || strings.HasSuffix(e.Name, ".disabled") {
				scan()
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			log.Printf("监听插件目录：%v", err)
			scan()
		}
	}
}
