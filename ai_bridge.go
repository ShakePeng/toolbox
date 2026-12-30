package main

import (
	"context"
	"encoding/json"
	"github.com/ShakePeng/toolbox/sdk"
	"slices"
	"time"
)

const aiSupplierID = "ai-supplier"

type supplierInfo struct {
	ID, Name string
	Models   []string
}

// 仅用于引导用户确认调试目标。自定义项目不能直接接收翻译数据。
func (a *app) aiDebugTarget() *debugProject {
	id := aiSupplierID
	if a.plugins[id] != nil {
		tr := a.plugins["translate"]
		if !a.pluginEnabled(id) || a.storeBusy == id || tr == nil || slices.Contains(tr.manifest.Permissions, "ai") {
			return nil
		}
		id = "translate"
	}
	if p := a.projects[id]; p != nil {
		return p
	}
	return a.projects["custom-"+id]
}

func (a *app) aiUnavailable() string {
	if p := a.aiDebugTarget(); p != nil {
		if p.Official {
			if p.cancel == nil {
				return p.Name + " 已添加，尚未启动调试"
			}
			if p.status != "" {
				return p.Name + "：" + p.status
			}
			return p.Name + " 正在启动调试"
		}
		if p.cancel != nil {
			return p.Name + " 正以自定义插件运行，请停止调试后切换到官方插件调试"
		}
		return p.Name + " 已添加，请以官方插件身份开始调试"
	}
	if a.plugins[aiSupplierID] == nil {
		return "请先安装 AI 供应商插件"
	}
	if !a.pluginEnabled(aiSupplierID) {
		return "AI 供应商插件已停用"
	}
	if a.storeBusy == aiSupplierID {
		return "AI 供应商插件正在变更，请稍后重试"
	}
	if plugin := a.plugins["translate"]; plugin != nil && !slices.Contains(plugin.manifest.Permissions, "ai") {
		return "请先在插件商店更新划词翻译至 v0.1.3 或更高版本"
	}
	return ""
}

func (a *app) loadSuppliers(d *providerDraft) {
	if a.win == nil || a.aiUnavailable() != "" || d.loading {
		return
	}
	p := a.plugins[aiSupplierID]
	d.loading = true
	d.loadErr = ""
	p.pending++
	p.calls++
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		reply, err := p.process.Call(ctx, sdk.Command{Action: "suppliers"})
		var list []supplierInfo
		if err == nil {
			err = json.Unmarshal(reply.Data, &list)
		}
		a.win.Update(func() {
			p.pending--
			if a.draft != d {
				return
			}
			d.loading = false
			if err != nil || p != a.plugins[aiSupplierID] {
				d.loadErr = "读取供应商失败，请刷新列表"
				return
			}
			d.suppliers = list
			a.ensureDraftSupplier(d)
		})
	}()
}

// 翻译插件提供模型选择，密钥始终留在供应商插件内。
type aiRequest struct {
	ID, Text, Target, SupplierID, Model string
	Proxy                               bool
}
type aiProgress struct {
	ID, Text, Error string
	Done            bool
}

func (a *app) forwardAI(q aiRequest, provider Provider, done func(aiProgress)) {
	fail := func(reason string) { done(aiProgress{ID: q.ID, Done: true, Error: reason}) }
	if reason := a.aiUnavailable(); reason != "" {
		fail(reason)
		return
	}
	if !provider.Configured || provider.Kind != "openai-compatible" || q.ID == "" {
		fail("请先配置 AI 翻译")
		return
	}
	p := a.plugins[aiSupplierID]
	q.SupplierID, q.Model, q.Proxy = provider.SupplierID, provider.Model, provider.UseSystemProxy
	action := "status"
	if q.Text != "" {
		action = "translate"
	}
	data, err := json.Marshal(q)
	if err != nil {
		fail("翻译参数无效")
		return
	}
	p.pending++
	p.calls++
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		reply, err := p.process.Call(ctx, sdk.Command{Action: action, Data: data})
		var result aiProgress
		if err == nil {
			err = json.Unmarshal(reply.Data, &result)
		}
		a.win.Update(func() {
			p.pending--
			if a.quitting {
				return
			}
			if err != nil || result.ID != q.ID || a.plugins[aiSupplierID] != p || !a.pluginEnabled(aiSupplierID) {
				fail("AI 翻译失败，请检查供应商和模型配置")
				return
			}
			done(result)
		})
	}()
}

func (a *app) testAITranslation(p Provider) {
	a.toast("AI 翻译：正在测试连接…")
	q := aiRequest{ID: sdk.NewTraceID(), Text: "hello", Target: "zh-CN"}
	var receive func(aiProgress)
	receive = func(r aiProgress) {
		if r.Error != "" {
			a.toast(r.Error)
			return
		}
		if r.Done {
			a.toast("AI 翻译：连接正常，翻译可用")
			return
		}
		q.Text = ""
		time.AfterFunc(150*time.Millisecond, func() {
			a.win.Update(func() {
				if !a.quitting {
					a.forwardAI(q, p, receive)
				}
			})
		})
	}
	a.forwardAI(q, p, receive)
}

func (a *app) translationSuppliers(done func([]byte)) {
	finish := func(list []supplierInfo, msg string) {
		data, _ := json.Marshal(struct {
			Suppliers       []supplierInfo
			Message, Action string
		}{list, msg, a.supplierHelpLabel()})
		done(data)
	}
	if reason := a.aiUnavailable(); reason != "" {
		finish(nil, reason)
		return
	}
	p := a.plugins[aiSupplierID]
	p.pending++
	p.calls++
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		reply, err := p.process.Call(ctx, sdk.Command{Action: "suppliers"})
		var list []supplierInfo
		if err == nil {
			err = json.Unmarshal(reply.Data, &list)
		}
		a.win.Update(func() {
			p.pending--
			if err != nil || a.plugins[aiSupplierID] != p {
				finish(nil, "读取供应商失败")
				return
			}
			finish(list, "")
		})
	}()
}

func (a *app) supplierHelpLabel() string {
	if a.aiUnavailable() == "" || a.storeBusy != "" {
		return ""
	}
	if p := a.aiDebugTarget(); p != nil {
		if p.cancel == nil {
			return "调试官方插件"
		}
		return "前往插件开发"
	}
	if a.plugins[aiSupplierID] != nil && !a.pluginEnabled(aiSupplierID) {
		return "启用 AI 供应商"
	}
	return "前往插件商店"
}
func (a *app) supplierHelp() {
	switch a.supplierHelpLabel() {
	case "调试官方插件", "前往插件开发":
		p := a.aiDebugTarget()
		a.featureModal = ""
		a.section = "custom"
		a.showMain()
		if p.cancel == nil {
			a.pickProject(p.Dir, true)
		}
	case "前往插件商店":
		a.featureModal = ""
		a.section = "store"
		a.storePage.filter = ""
		a.storePage.query = "AI 供应商"
		a.showMain()
	case "启用 AI 供应商":
		a.setPluginEnabled(aiSupplierID, true)
	}
}
