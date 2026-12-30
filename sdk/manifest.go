package sdk

import (
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SearchPreset 为网页搜索插件随包提供的搜索引擎。
type SearchPreset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	URL     string `json:"url"`
}

// 保留已有插件使用的权限常量。
const (
	PermClipboard     = "clipboard"     // 读写剪贴板
	PermFiles         = "files"         // 选择并读写本机文件
	PermNetwork       = "network"       // 访问网络
	PermScreen        = "screen"        // 读取屏幕内容和窗口列表
	PermOpenExternal  = "openExternal"  // 用其他应用打开链接或文件
	PermAccessibility = "accessibility" // 读取其他应用中的选中文本
)

//go:embed permissions.json
var permissionData []byte

// Permissions 与打包脚本共用同一份声明，按文件顺序展示。
var Permissions []struct {
	Name        string `json:"id"`
	Label       string `json:"name"`
	Description string `json:"description"`
}

func init() {
	if err := json.Unmarshal(permissionData, &Permissions); err != nil {
		panic(err)
	}
}

// PermissionLabel 返回权限的用户可读说明，未知权限返回空串。
func PermissionLabel(name string) string {
	for _, p := range Permissions {
		if p.Name == name {
			return p.Description
		}
	}
	return ""
}

// Manifest 的空类型兼容原生插件，配置型插件只声明宿主支持的能力。
type Capabilities struct {
	Settings    bool   `json:"settings,omitempty"`
	QuickAction string `json:"quickAction,omitempty"`
	Search      bool   `json:"search,omitempty"`
	AcceptsText bool   `json:"acceptsText,omitempty"`
}

type Manifest struct {
	Capabilities   Capabilities   `json:"capabilities,omitzero"`
	Category       string         `json:"category,omitempty"`
	Type           string         `json:"type,omitempty"`
	Label          string         `json:"label,omitempty"`
	GitOnly        bool           `json:"gitOnly,omitempty"`
	AcceptsText    bool           `json:"acceptsText,omitempty"`
	Presets        []SearchPreset `json:"presets,omitempty"`
	IconSVG        string         `json:"iconSVG,omitempty"`
	SelectionCount int            `json:"selectionCount,omitempty"`
	Description    string         `json:"description,omitempty"`
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Keyword        string         `json:"keyword"`
	// Hotkey 是插件建议的全局快捷键，宿主安装后可让用户覆盖或清除。
	Hotkey     string `json:"hotkey,omitempty"`
	APIVersion int    `json:"apiVersion"`
	// Author 是插件作者或发布方名称，最长 64 个字符。
	Author string `json:"author,omitempty"`
	// Permissions 是插件使用的权限，必须全部在 Permissions 中。
	// 宿主不校验签名，该字段随安装包分发并在安装前展示。
	Permissions []string `json:"permissions,omitempty"`
	Entry       string   `json:"entry,omitempty"`
}

var validID = regexp.MustCompile("^[a-z][a-z0-9-]{0,63}$")

func (m Manifest) Validate() error {
	if m.Category != "" && !slices.ContainsFunc(Categories, func(c Category) bool { return c.ID == m.Category }) {
		return errors.New("未知插件分类：" + m.Category)
	}
	if !validID.MatchString(m.ID) || strings.TrimSpace(m.Name) == "" {
		return errors.New("插件 ID 或名称无效")
	}
	switch m.Type {
	case "":
	case "search":
		if m.ID != "web-search" {
			return errors.New("未知搜索插件")
		}
	case "project":
		if (m.ID != "vscode" && m.ID != "trae" && m.ID != "fork") || m.Label == "" || m.GitOnly != (m.ID == "fork") {
			return errors.New("不支持的项目启动工具")
		}
	default:
		return errors.New("不支持的插件类型")
	}
	if m.APIVersion != APIVersion {
		return errors.New("插件协议版本不兼容")
	}
	if utf8.RuneCountInString(m.Keyword) < 2 || strings.IndexFunc(m.Keyword, unicode.IsSpace) >= 0 {
		return errors.New("触发词至少两个字符且不能包含空白")
	}
	if m.Hotkey != "" && (utf8.RuneCountInString(m.Hotkey) > 64 || strings.IndexFunc(m.Hotkey, unicode.IsSpace) >= 0) {
		return errors.New("快捷键长度不能超过 64 且不能包含空白")
	}
	if utf8.RuneCountInString(m.Author) > 64 {
		return errors.New("插件作者名称过长")
	}
	// 配置型插件由宿主代为执行，权限取决于宿主，声明了也无法兑现。
	if m.Type != "" && len(m.Permissions) > 0 {
		return errors.New("配置插件不能声明权限")
	}
	for i, p := range m.Permissions {
		if PermissionLabel(p) == "" {
			return errors.New("未知权限：" + p)
		}
		// 同一权限只允许声明一次；判断范围限定在已遍历的前缀上，避免 O(n²) 以外的复杂写法。
		for _, q := range m.Permissions[:i] {
			if q == p {
				return errors.New("权限重复声明：" + p)
			}
		}
	}
	return nil
}

// ValidEntry 只接受开发工具生成的「插件 ID-纳秒时间戳」文件名。
func (m Manifest) ValidEntry() bool {
	stamp, ok := strings.CutPrefix(strings.TrimSuffix(m.Entry, ".exe"), m.ID+"-")
	return validID.MatchString(m.ID) && ok && buildStamp.MatchString(stamp)
}

var buildStamp = regexp.MustCompile("^[0-9]{19}$")
