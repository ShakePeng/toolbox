package main

import (
	"context"
	"github.com/ShakePeng/toolbox/sdk"
	"testing"
)

func TestNativeSearchRegistration(t *testing.T) {
	a := &app{settings: defaultSettings()}
	a.settings.LauncherVSCodeCommand = "work"
	m := sdk.Manifest{ID: "vscode", Name: "VS Code 快速打开", Keyword: "code", Capabilities: sdk.Capabilities{Search: true, Settings: true}}
	a.applyPlugins(context.Background(), []sdk.Manifest{m})
	if len(a.pluginCommands) != 1 || a.pluginKeyword("vscode") != "work" || a.configPlugin("vscode") != nil {
		t.Fatal("原生项目插件注册失败")
	}
	a.settings.PluginKeywords = map[string]string{"vscode": ""}
	a.applyPlugins(context.Background(), []sdk.Manifest{m})
	if len(a.pluginCommands) != 1 || a.pluginKeyword("vscode") != "" || len(a.pluginCommands[0].Names) != 1 {
		t.Fatal("清除触发词后只保留名称")
	}
}
