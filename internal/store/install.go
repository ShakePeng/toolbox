package store

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ShakePeng/toolbox/sdk"
)

type Manager struct {
	Dir, Platform, Host string
	Client              *http.Client
	Local               bool
}

func Newer(next, old string) bool {
	if !sdk.ValidPackageVersion(next) || !sdk.ValidPackageVersion(old) {
		return false
	}
	a, b := strings.Split(next, "."), strings.Split(old, ".")
	for i := range a {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

// 插件索引不做签名校验，只校验清单、版本、宿主版本和平台产物。
func (m Manager) Verify(p Plugin) error {
	if !sdk.ValidPackageVersion(p.Version) || p.Entry != "" {
		return errors.New("插件版本或入口无效")
	}
	if p.MinHost != "" && (!sdk.ValidPackageVersion(p.MinHost) || !sdk.ValidPackageVersion(m.Host) || Newer(p.MinHost, m.Host)) {
		return errors.New("请先更新 Toolbox")
	}
	a, ok := p.Assets[m.Platform]
	if !ok || !fs.ValidPath(a.Entry) || !filepath.IsLocal(a.Entry) || strings.ContainsAny(a.Entry, "\\:") || a.Size <= 0 || a.Size > 128<<20 {
		return errors.New("插件不适用于当前平台")
	}
	return nil
}

func (m Manager) source(ctx context.Context, p Plugin) (io.ReadCloser, error) {
	a := p.Assets[m.Platform]
	// 离线升级也只使用索引声明的包，摘要和大小由 Install 统一校验。
	archive, err := os.Open(filepath.Join(m.Dir, "packages", a.SHA256+".zip"))
	if err == nil {
		return archive, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	if m.Local {
		return nil, errors.New("本地商店缺少插件包，请重新导入候选包")
	}
	if !strings.HasPrefix(a.URL, "https://github.com/ShakePeng/toolbox-plugins/releases/download/") {
		return nil, errors.New("下载地址无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return nil, err
	}
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 || resp.Request.URL.Scheme != "https" {
		resp.Body.Close()
		return nil, fmt.Errorf("下载失败 HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func unpack(path, dir string) error {
	return extractZip(path, dir, false)
}

func extractZip(path, dir string, custom bool) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	remaining := int64(512 << 20)
	if len(z.File) > 4096 {
		return errors.New("插件文件过多")
	}
	seen := make(map[string]bool)
	for _, f := range z.File {
		if custom {
			key := strings.ToLower(strings.TrimSuffix(f.Name, "/"))
			if seen[key] {
				return errors.New("ZIP 中存在重复路径")
			}
			seen[key] = true
			if strings.HasSuffix(f.Name, "/") && fs.ValidPath(key) && key != "." && !strings.ContainsAny(key, "\\:") && f.UncompressedSize64 == 0 && f.Mode()&os.ModeSymlink == 0 {
				continue
			}
			if key == "manifest.json" && f.UncompressedSize64 > 256<<10 {
				return errors.New("插件清单超过 256 KiB")
			}
		}
		if !fs.ValidPath(f.Name) || !f.Mode().IsRegular() || strings.ContainsAny(f.Name, "\\:") || f.UncompressedSize64 > uint64(remaining) {
			return errors.New("插件包文件不合法")
		}
		name, err := filepath.Localize(f.Name)
		if err != nil {
			return err
		}
		if err = root.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600|f.Mode().Perm()&0100)
		if err != nil {
			in.Close()
			return err
		}
		n, err := io.Copy(out, io.LimitReader(in, remaining+1))
		in.Close()
		if err = errors.Join(err, out.Close()); err != nil {
			return err
		}
		remaining -= n
		if remaining < 0 {
			return errors.New("插件包过大")
		}
	}
	return nil
}

func (m Manager) path(p Plugin) string { return filepath.Join(m.Dir, "installed", p.ID, p.Version) }
func (m Manager) Manifest(p Plugin) sdk.Manifest {
	v := p.Manifest
	v.Entry = filepath.Join(m.path(p), p.Assets[m.Platform].Entry)
	return v
}

type State struct {
	Current  Plugin
	Previous *Plugin
}

func (m Manager) Load() (map[string]State, error) {
	result := map[string]State{}
	dirs, err := os.ReadDir(filepath.Join(m.Dir, "installed"))
	if os.IsNotExist(err) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	var failures []error
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(m.Dir, "installed", d.Name(), "active.json"))
		if os.IsNotExist(err) {
			continue
		}
		var s State
		if err != nil || json.Unmarshal(data, &s) != nil || s.Current.ID != d.Name() || m.Verify(s.Current) != nil {
			failures = append(failures, fmt.Errorf("无效安装记录 %s", d.Name()))
			continue
		}
		result[d.Name()] = s
	}
	return result, errors.Join(failures...)
}

func (m Manager) Install(ctx context.Context, p Plugin, old State) (State, error) {
	if err := m.Verify(p); err != nil {
		return old, err
	}
	if old.Current.ID != "" && (old.Current.Keyword != p.Keyword || old.Current.Name != p.Name) {
		return old, errors.New("更新不能改变已注册的名称或触发词")
	}
	if old.Current.ID != "" && (old.Current.ID != p.ID || !Newer(p.Version, old.Current.Version)) {
		return old, errors.New("仅允许升级到更新版本")
	}
	a := p.Assets[m.Platform]
	if !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(a.SHA256) {
		return old, errors.New("摘要无效")
	}
	dir := filepath.Dir(m.path(p))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return old, err
	}
	tmp, err := os.MkdirTemp(dir, ".stage-")
	if err != nil {
		return old, err
	}
	defer os.RemoveAll(tmp)
	in, err := m.source(ctx, p)
	if err != nil {
		return old, err
	}
	defer in.Close()
	archive := filepath.Join(tmp, "package.zip")
	f, err := os.Create(archive)
	if err != nil {
		return old, err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(in, a.Size+1))
	if err = errors.Join(err, f.Close()); err != nil {
		return old, err
	}
	if n != a.Size || fmt.Sprintf("%x", hash.Sum(nil)) != a.SHA256 {
		return old, errors.New("插件包完整性校验失败")
	}
	payload := filepath.Join(tmp, "payload")
	if err = os.Mkdir(payload, 0700); err != nil {
		return old, err
	}
	if err = unpack(archive, payload); err != nil {
		return old, err
	}
	entry := filepath.Join(payload, a.Entry)
	if info, err := os.Lstat(entry); err != nil || !info.Mode().IsRegular() {
		return old, errors.New("插件入口不存在")
	}
	if p.Type != "" {
		if a.Entry != "manifest.json" {
			return old, errors.New("配置插件入口无效")
		}
		data, e := os.ReadFile(entry)
		if e != nil {
			return old, e
		}
		var config sdk.Manifest
		if json.Unmarshal(data, &config) != nil || !reflect.DeepEqual(config, p.Manifest) {
			return old, errors.New("配置插件内容与索引清单不一致")
		}
		err = os.Chmod(entry, 0600)
	} else {
		err = os.Chmod(entry, 0700)
	}
	if err != nil {
		return old, err
	}
	state := State{Current: p}
	if old.Current.ID != "" {
		state.Previous = &old.Current
	}
	data, err := json.Marshal(state)
	if err != nil {
		return old, err
	}
	record := filepath.Join(tmp, "active.json")
	if err = os.WriteFile(record, data, 0600); err != nil {
		return old, err
	}
	if err = ctx.Err(); err != nil {
		return old, err
	}
	// 首装可能在提交目录后、写 active.json 前断电。隔离无记录的目录，
	// 只用本次重新校验和解压的内容恢复，保留原件供排查。
	if old.Current.ID == "" {
		if _, e := os.Lstat(filepath.Join(dir, "active.json")); e == nil {
			return old, errors.New("插件已有安装记录，请先重新加载")
		} else if !os.IsNotExist(e) {
			return old, e
		}
		if _, e := os.Lstat(m.path(p)); e == nil {
			orphan, e := os.MkdirTemp(dir, ".interrupted-")
			if e != nil {
				return old, e
			}
			if e = os.Rename(m.path(p), filepath.Join(orphan, p.Version)); e != nil {
				return old, e
			}
		} else if !os.IsNotExist(e) {
			return old, e
		}
	}
	if err = os.Rename(payload, m.path(p)); err != nil {
		return old, err
	}
	if err = os.Rename(record, filepath.Join(dir, "active.json")); err != nil {
		return old, errors.Join(err, os.RemoveAll(m.path(p)))
	}
	if prev := old.Previous; prev != nil && prev.ID == p.ID && m.Verify(*prev) == nil && !slices.Contains([]string{p.Version, old.Current.Version}, prev.Version) {
		if err = os.RemoveAll(m.path(*prev)); err != nil {
			return state, fmt.Errorf("已更新，清理历史版本失败：%w", err)
		}
	}
	return state, nil
}

func (m Manager) Remove(p Plugin) error {
	if err := m.Verify(p); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Dir(m.path(p)))
}
