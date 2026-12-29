package sdk

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestServe(t *testing.T) {
	var out bytes.Buffer
	err := Serve(strings.NewReader("{\"Action\":\"open\",\"Args\":[\"文件 A\"]}\n{\"Action\":\"theme\",\"Light\":true}"), &out, func(c Command) Reply {
		if c.Action == "open" && (len(c.Args) != 1 || c.Args[0] != "文件 A") {
			t.Fatal(c)
		}
		return Reply{Light: c.Light}
	})
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(&out)
	var api int
	if d.Decode(&api) != nil || api != APIVersion {
		t.Fatal("握手失败")
	}
	for _, light := range []bool{false, true} {
		var r Reply
		if d.Decode(&r) != nil || r.Light != light {
			t.Fatal("响应顺序错误")
		}
	}
	if Serve(strings.NewReader("{"), &out, nil) == nil {
		t.Fatal("未拒绝损坏的消息")
	}
}

func TestManifestPermissions(t *testing.T) {
	base := func() Manifest {
		return Manifest{ID: "demo", Name: "示例", Keyword: "demo", APIVersion: APIVersion}
	}
	if err := base().Validate(); err != nil {
		t.Fatal("未声明权限的清单应有效", err)
	}
	m := base()
	if len(Permissions) != 34 {
		t.Fatal("权限数量错误", len(Permissions))
	}
	for _, p := range Permissions {
		if p.Name == "" || p.Label == "" || p.Description == "" {
			t.Fatal("权限定义不完整", p)
		}
		m.Permissions = append(m.Permissions, p.Name)
	}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	m.Permissions = []string{PermClipboard, PermNetwork}
	m.Author = "Toolbox"
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	m.Permissions = []string{PermClipboard, PermClipboard}
	if m.Validate() == nil {
		t.Fatal("重复权限未被拒绝")
	}
	m.Permissions = []string{"unknownPermission"}
	if m.Validate() == nil {
		t.Fatal("未知权限未被拒绝")
	}
	m.Permissions = nil
	m.Author = strings.Repeat("长", 65)
	if m.Validate() == nil {
		t.Fatal("过长的作者名未被拒绝")
	}
	m.Author = ""
	m.Type = "search"
	m.ID = "web-search"
	m.Permissions = []string{PermNetwork}
	if m.Validate() == nil {
		t.Fatal("配置插件不应允许声明权限")
	}
	if PermissionLabel(PermScreen) == "" || PermissionLabel("unknownPermission") != "" {
		t.Fatal("权限说明缺失")
	}
}
