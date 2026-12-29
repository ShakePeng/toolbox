package store

import (
	"debug/macho"
	"debug/pe"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/ShakePeng/toolbox/sdk"
)

// Custom 的清单保留作者 ID，只有注册时才使用宿主标识。
type Custom struct {
	sdk.PackageManifest
	Dir string
}

func (p Custom) Key() string { return "custom-" + p.ID }
func (p Custom) Runtime() sdk.Manifest {
	m := p.Manifest
	m.ID = p.Key()
	m.Entry = filepath.Join(p.Dir, filepath.FromSlash(p.Entry))
	return m
}

func (p Custom) Discard() {
	if err := os.RemoveAll(p.Dir); err != nil {
		log.Printf("清理插件目录失败：%v", err)
	}
}

func (m Manager) readCustom(dir string) (Custom, error) {
	p := Custom{Dir: dir}
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return p, fmt.Errorf("读取 ZIP 根目录 manifest.json：%w", err)
	}
	if err = json.Unmarshal(data, &p.PackageManifest); err != nil {
		return p, fmt.Errorf("清单格式错误：%w", err)
	}
	if err = p.Validate(); err != nil {
		return p, err
	}
	if p.Platform != m.Platform {
		return p, fmt.Errorf("插件适用于 %s，当前平台为 %s", p.Platform, m.Platform)
	}
	if p.MinHost != "" && (!sdk.ValidPackageVersion(m.Host) || Newer(p.MinHost, m.Host)) {
		return p, fmt.Errorf("需要 Toolbox %s 或更高版本", p.MinHost)
	}
	path := p.Runtime().Entry
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return p, errors.New("未找到清单指定的入口程序")
	}
	return p, nil
}

func checkProgram(path, platform string) error {
	if platform == "windows-amd64" {
		f, err := pe.Open(path)
		if err != nil {
			return fmt.Errorf("Windows 程序格式错误：%w", err)
		}
		defer f.Close()
		if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || f.Characteristics&pe.IMAGE_FILE_DLL != 0 || f.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE == 0 {
			return errors.New("需要 Windows x64 可执行程序")
		}
		return nil
	}
	f, err := macho.Open(path)
	if err == nil {
		defer f.Close()
		if f.Cpu == macho.CpuArm64 && f.Type == macho.TypeExec {
			return nil
		}
	} else if fat, e := macho.OpenFat(path); e == nil {
		defer fat.Close()
		for _, arch := range fat.Arches {
			if arch.Cpu == macho.CpuArm64 && arch.Type == macho.TypeExec {
				return nil
			}
		}
	}
	return errors.New("需要支持 Apple Silicon 的 macOS 可执行程序")
}

// 先固定文件副本，确认后直接提交已检查的内容，不再读取用户选择的路径。
func (m Manager) PrepareCustom(path string) (Custom, error) {
	var p Custom
	src, err := os.Open(path)
	if err != nil {
		return p, err
	}
	defer src.Close()
	if info, e := src.Stat(); e != nil || !info.Mode().IsRegular() || info.Size() > 128<<20 {
		return p, errors.New("请选择不超过 128 MiB 的 ZIP 文件")
	}
	if err = os.MkdirAll(m.Dir, 0700); err != nil {
		return p, err
	}
	zipFile, err := os.CreateTemp(m.Dir, ".import-*")
	if err != nil {
		return p, err
	}
	defer func() {
		if e := os.Remove(zipFile.Name()); e != nil {
			log.Printf("清理导入文件失败：%v", e)
		}
	}()
	n, err := io.Copy(zipFile, io.LimitReader(src, 128<<20+1))
	if err = errors.Join(err, zipFile.Close()); err != nil {
		return p, err
	}
	if n > 128<<20 {
		return p, errors.New("ZIP 超过 128 MiB")
	}
	dir, err := os.MkdirTemp(m.Dir, ".pending-*")
	if err != nil {
		return p, err
	}
	defer func() {
		if err != nil {
			Custom{Dir: dir}.Discard()
		}
	}()
	if err = extractZip(zipFile.Name(), dir, true); err != nil {
		return p, fmt.Errorf("解压插件失败：%w", err)
	}
	if p, err = m.readCustom(dir); err != nil {
		return p, err
	}
	if err = checkProgram(p.Runtime().Entry, p.Platform); err != nil {
		return p, err
	}
	if p.Platform == "darwin-arm64" {
		err = os.Chmod(p.Runtime().Entry, 0700)
	}
	return p, err
}

// 每次生成独立目录，避免重装相同版本时破坏仍在使用的文件。
func (m Manager) CommitCustom(p, old Custom) (Custom, error) {
	base := filepath.Join(m.Dir, p.Key())
	if err := os.MkdirAll(base, 0700); err != nil {
		return old, err
	}
	name := "build-" + strings.TrimPrefix(filepath.Base(p.Dir), ".pending-")
	dest := filepath.Join(base, name)
	if err := os.Rename(p.Dir, dest); err != nil {
		return old, err
	}
	p.Dir = dest
	data, _ := json.Marshal(name)
	tmp := filepath.Join(base, "active.tmp")
	err := os.WriteFile(tmp, data, 0600)
	if err == nil {
		err = os.Rename(tmp, filepath.Join(base, "active.json"))
	}
	if err != nil {
		p.Discard()
		return old, err
	}
	if old.Dir != "" {
		old.Discard()
	}
	return p, nil
}

func (m Manager) LoadCustom() (map[string]Custom, error) {
	out := map[string]Custom{}
	entries, err := os.ReadDir(m.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	for _, e := range entries {
		// 上次在选择文件或确认安装期间退出时，清理未提交的临时副本。
		if strings.HasPrefix(e.Name(), ".pending-") || strings.HasPrefix(e.Name(), ".import-") {
			Custom{Dir: filepath.Join(m.Dir, e.Name())}.Discard()
			continue
		}
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "custom-") {
			continue
		}
		base := filepath.Join(m.Dir, e.Name())
		data, readErr := os.ReadFile(filepath.Join(base, "active.json"))
		if errors.Is(readErr, os.ErrNotExist) {
			continue
		}
		var name string
		if readErr != nil || json.Unmarshal(data, &name) != nil || !strings.HasPrefix(name, "build-") || filepath.Base(name) != name || strings.ContainsAny(name, "\\:") {
			err = errors.Join(err, fmt.Errorf("%s 的安装记录无效", e.Name()))
			continue
		}
		p, loadErr := m.readCustom(filepath.Join(base, name))
		if loadErr == nil && p.Key() != e.Name() {
			loadErr = errors.New("插件 ID 与安装记录不一致")
		}
		if loadErr != nil {
			err = errors.Join(err, fmt.Errorf("%s 的插件清单无效：%w", e.Name(), loadErr))
			continue
		}
		out[p.Key()] = p
	}
	return out, err
}

func (m Manager) RemoveCustom(p Custom) error {
	if err := os.Remove(filepath.Join(m.Dir, p.Key(), "active.json")); err != nil {
		return err
	}
	p.Discard()
	return nil
}
