// 在临时目录验证本机候选包，不改写用户安装记录。
package main

import (
	"context"
	"crypto/sha256"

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
	host := flag.String("host", "3.2.0", "宿主版本")
	flag.Parse()
	if flag.NArg() == 0 {
		return fmt.Errorf("请指定本地候选索引")
	}
	dir, err := os.MkdirTemp("", "toolbox-preview-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	packages := filepath.Join(dir, "packages")
	if err = os.MkdirAll(packages, 0700); err != nil {
		return err
	}
	var catalog store.Catalog
	platform := runtime.GOOS + "-" + runtime.GOARCH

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

			if err = os.WriteFile(filepath.Join(packages, a.SHA256+".zip"), data, 0600); err != nil {
				return err
			}
			catalog.Plugins = append(catalog.Plugins, item)
		}
	}
	if len(catalog.Plugins) == 0 {
		return fmt.Errorf("没有当前平台的候选包")
	}
	manager := store.Manager{Dir: dir, Host: *host, Platform: platform, Local: true}
	states := map[string]store.State{}
	for _, item := range catalog.Plugins {
		state, e := manager.Install(context.Background(), item, states[item.ID])
		if e != nil {
			return fmt.Errorf("%s 安装验证失败：%w", item.ID, e)
		}
		states[item.ID] = state
	}
	for _, state := range states {
		if e := manager.Remove(state.Current); e != nil {
			return e
		}
	}
	fmt.Println("候选包安装及卸载验证通过", len(catalog.Plugins))
	return nil
}
