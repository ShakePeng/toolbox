package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/ShakePeng/toolbox/sdk"
)

type VersionNote struct {
	Version      string `json:"version"`
	Date         string `json:"date"`
	ReleaseNotes string `json:"releaseNotes"`
}
type Details struct {
	ID          string        `json:"id"`
	Description string        `json:"description"`
	Features    []string      `json:"features"`
	Usage       string        `json:"usage"`
	Versions    []VersionNote `json:"versions"`
}

func ReadDetails(dir string, item Plugin) (Details, error) {
	if err := item.Manifest.Validate(); err != nil {
		return Details{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, item.ID+".json"))
	if err != nil {
		return Details{}, err
	}
	return decodeDetails(data, item.ID)
}
func decodeDetails(data []byte, id string) (Details, error) {
	var d Details
	if err := json.Unmarshal(data, &d); err != nil {
		return Details{}, err
	}
	if d.ID != id || d.Description == "" {
		return Details{}, errors.New("详情与插件不匹配")
	}
	for _, v := range d.Versions {
		if !sdk.ValidPackageVersion(v.Version) {
			return Details{}, errors.New("版本格式错误")
		}
	}
	return d, nil
}

// 详情按插件独立缓存。发布新版本后再请求，离线时保留旧记录。
func (m Manager) Details(ctx context.Context, item Plugin) (Details, error) {
	if err := item.Manifest.Validate(); err != nil {
		return Details{}, err
	}
	dir := filepath.Join(m.Dir, "details")
	name := item.ID + ".json"
	path := filepath.Join(dir, name)
	cached, cacheErr := ReadDetails(dir, item)
	if cacheErr == nil {
		if slices.ContainsFunc(cached.Versions, func(v VersionNote) bool { return v.Version == item.Version }) {
			return cached, nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://raw.githubusercontent.com/ShakePeng/toolbox-plugins/main/store/details/"+name, nil)
	if err != nil {
		return cached, err
	}
	client := m.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return cached, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return cached, fmt.Errorf("插件详情 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil {
		return cached, err
	}
	if len(data) > 1<<20 {
		return cached, errors.New("插件详情过大")
	}
	d, err := decodeDetails(data, item.ID)
	if err != nil {
		return cached, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return d, err
	}
	f, err := os.CreateTemp(dir, ".detail-*")
	if err != nil {
		return d, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return d, err
	}
	return d, os.Rename(f.Name(), path)
}
