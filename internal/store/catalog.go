// Package store 读取插件商店索引。索引只用于展示，不能作为运行许可。
package store

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ShakePeng/toolbox-plugins/sdk"
)

type Asset struct {
	Entry  string `json:"entry"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type Plugin struct {
	MinHost      string `json:"minHostVersion,omitempty"`
	ReleaseNotes string `json:"releaseNotes,omitempty"`
	sdk.Manifest
	Version string           `json:"version"`
	Assets  map[string]Asset `json:"assets"`
}

type Catalog struct {
	Plugins []Plugin `json:"plugins"`
}

func Read(r io.Reader) (Catalog, error) {
	var catalog struct {
		Catalog
		Extended []Plugin `json:"extendedPlugins"`
	}
	dec := json.NewDecoder(r)
	if err := dec.Decode(&catalog); err != nil {
		return Catalog{}, err
	}
	if catalog.Plugins == nil || dec.Decode(new(any)) != io.EOF {
		return Catalog{}, errors.New("插件索引格式错误")
	}
	// 旧宿主只读取 plugins，避免新增权限使整份索引失效。
	catalog.Plugins = append(catalog.Plugins, catalog.Extended...)
	ids := map[string]bool{}
	for _, p := range catalog.Plugins {
		if ids[p.ID] || p.Version == "" || p.Entry != "" || len(p.Assets) == 0 {
			return Catalog{}, fmt.Errorf("插件条目异常：%s", p.ID)
		}
		ids[p.ID] = true
		if p.APIVersion != sdk.APIVersion {
			continue
		}
		if err := p.Validate(); err != nil {
			return Catalog{}, fmt.Errorf("插件 %s：%w", p.ID, err)
		}
		for platform, a := range p.Assets {
			sum, err := hex.DecodeString(a.SHA256)
			if err != nil || len(sum) != 32 || a.Size <= 0 || a.Entry == "" || a.URL == "" {
				return Catalog{}, fmt.Errorf("插件 %s 的 %s 产物信息无效", p.ID, platform)
			}
		}
	}
	return catalog.Catalog, nil
}

func (c Catalog) Search(query, platform string) []Plugin {
	query = strings.ToLower(strings.TrimSpace(query))
	var list []Plugin
	for _, p := range c.Plugins {
		if _, ok := p.Assets[platform]; !ok || p.APIVersion != sdk.APIVersion {
			continue
		}
		if strings.Contains(strings.ToLower(p.ID+" "+p.Name+" "+p.Keyword), query) {
			list = append(list, p)
		}
	}
	return list
}
