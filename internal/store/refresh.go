package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// 网络更新从官方仓库拉取索引。未发布、断网或校验失败均保留上次可用的索引。
func (m Manager) Refresh(ctx context.Context) (Catalog, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://raw.githubusercontent.com/ShakePeng/toolbox-plugins/main/store/index.json", nil)
	if err != nil {
		return Catalog{}, err
	}
	client := m.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return Catalog{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Catalog{}, fmt.Errorf("刷新索引 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20+1))
	if err != nil {
		return Catalog{}, err
	}
	if len(data) > 4<<20 {
		return Catalog{}, errors.New("插件索引过大")
	}
	catalog, err := Read(bytes.NewReader(data))
	if err != nil {
		return Catalog{}, err
	}
	m.Local = false
	supported := catalog.Search("", m.Platform)
	if len(supported) == 0 {
		return Catalog{}, errors.New("暂无当前平台的已发布插件")
	}
	for _, p := range supported {
		if err = m.Verify(p); err != nil {
			return Catalog{}, err
		}
	}
	if err = os.MkdirAll(m.Dir, 0700); err != nil {
		return Catalog{}, err
	}
	tmp, err := os.CreateTemp(m.Dir, ".index-")
	if err != nil {
		return Catalog{}, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return Catalog{}, err
	}
	if err = os.Rename(tmp.Name(), filepath.Join(m.Dir, "index.json")); err != nil {
		return Catalog{}, err
	}
	return catalog, nil
}
