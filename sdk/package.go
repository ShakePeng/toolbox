package sdk

import (
	"errors"
	"io/fs"
	"regexp"
	"strings"
)

// PackageManifest 只用于独立 ZIP，入口相对于压缩包根目录。
type PackageManifest struct {
	Manifest
	Version  string `json:"version"`
	Platform string `json:"platform"`
	MinHost  string `json:"minHostVersion,omitempty"`
}

var packageVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

// ValidPackageVersion 统一商店和本地包的三段版本规则。
func ValidPackageVersion(version string) bool { return packageVersion.MatchString(version) }

func (p PackageManifest) Validate() error {
	if err := p.Manifest.Validate(); err != nil {
		return err
	}
	if p.Type != "" {
		return errors.New("自定义插件仅支持原生程序")
	}
	if !ValidPackageVersion(p.Version) || p.MinHost != "" && !ValidPackageVersion(p.MinHost) {
		return errors.New("版本号须为三段数字，例如 1.0.0")
	}
	if !fs.ValidPath(p.Entry) || strings.ContainsAny(p.Entry, "\\:") {
		return errors.New("入口必须是包内相对路径")
	}
	switch p.Platform {
	case "darwin-arm64":
		parts := strings.Split(p.Entry, "/")
		if len(parts) != 4 || !strings.HasSuffix(parts[0], ".app") || parts[1] != "Contents" || parts[2] != "MacOS" {
			return errors.New("macOS 入口应指向 .app/Contents/MacOS/ 下的程序")
		}
	case "windows-amd64":
		if !strings.HasSuffix(strings.ToLower(p.Entry), ".exe") {
			return errors.New("Windows 入口应为 .exe 文件")
		}
	default:
		return errors.New("不支持的插件平台")
	}
	return nil
}
