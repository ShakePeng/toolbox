// 仅为开发版导入本机候选包到本地插件商店。
package main

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"toolbox/internal/store"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	app := flag.String("app", "", "宿主应用名：Toolbox 或 Toolbox V3 Dev，默认自动选择")
	flag.Parse()
	if flag.NArg() == 0 {
		return fmt.Errorf("请指定本地候选索引")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	name := *app
	if name == "" {
		name = "Toolbox"
		if _, err := os.Stat(filepath.Join(base, "Toolbox V3 Dev")); err == nil {
			name = "Toolbox V3 Dev"
		}
	}
	dir := filepath.Join(base, name, "local-store")
	packages := filepath.Join(dir, "packages")
	if err = os.MkdirAll(packages, 0700); err != nil {
		return err
	}
	var catalog store.Catalog
	platform := runtime.GOOS + "-" + runtime.GOARCH
	ids := map[string]bool{}
	for _, path := range flag.Args() {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		items, err := store.Read(f)
		f.Close()
		if err != nil {
			return err
		}
		for _, item := range items.Search("", platform) {
			a := item.Assets[platform]
			name := filepath.Base(a.URL)
			data, err := os.ReadFile(filepath.Join(filepath.Dir(path), name))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if int64(len(data)) != a.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != a.SHA256 {
				return fmt.Errorf("%s 校验失败", name)
			}
			if ids[item.ID] {
				return fmt.Errorf("重复插件 %s", item.ID)
			}
			ids[item.ID] = true
			if err = os.WriteFile(filepath.Join(packages, a.SHA256+".zip"), data, 0600); err != nil {
				return err
			}
			catalog.Plugins = append(catalog.Plugins, item)
		}
	}
	if len(ids) == 0 {
		return fmt.Errorf("没有当前平台的候选包")
	}
	raw, err := json.MarshalIndent(catalog, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "preview.tmp")
	if err = os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "index.json"))
}
