package sdk

import "testing"

func TestPackageManifest(t *testing.T) {
	p := PackageManifest{Manifest: Manifest{ID: "demo", Name: "示例", Keyword: "demo", APIVersion: APIVersion, Entry: "Demo.app/Contents/MacOS/Demo"}, Version: "1.0.0", Platform: "darwin-arm64"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.Platform, p.Entry = "windows-amd64", "demo.exe"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*PackageManifest){
		"清单":   func(m *PackageManifest) { m.ID = "../demo" },
		"入口":   func(m *PackageManifest) { m.Entry = "../demo.exe" },
		"协议":   func(m *PackageManifest) { m.APIVersion++ },
		"平台":   func(m *PackageManifest) { m.Platform = "darwin-arm64" },
		"版本":   func(m *PackageManifest) { m.Version = "1" },
		"权限":   func(m *PackageManifest) { m.Permissions = []string{"unknown"} },
		"配置插件": func(m *PackageManifest) { m.ID = "web-search"; m.Type = "search" },
	} {
		bad := p
		change(&bad)
		if bad.Validate() == nil {
			t.Errorf("未拒绝错误%s", name)
		}
	}
}
