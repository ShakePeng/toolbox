package main

import (
	"context"
	"encoding/json"
	"github.com/ShakePeng/toolbox/sdk"
	"time"
)

func nativeTool(id string) bool {
	return id == "image-compress" || id == "translate" || id == "screenshot"
}

func (a *app) hideTool(id string) {
	if p := a.plugins[id]; p != nil && p.process.Running() {
		a.callPlugin(p, sdk.Command{Action: "hide", Light: a.settings.LightTheme})
	}
}
func (a *app) showImageCompressor() { a.openCompressor(nil) }
func (a *app) openCompressor(paths []string) {
	p := a.plugins["image-compress"]
	if !a.settings.ImageCompress.Enabled {
		a.notify("图片压缩未开启，请先在功能中心打开")
		return
	}
	if p == nil || a.storeBusy == "image-compress" {
		return
	}
	if p.manifest.Capabilities.QuickAction != "" {
		a.callPlugin(p, sdk.Command{Action: "open", Light: a.settings.LightTheme, Args: paths})
		return
	}
	data, err := json.Marshal(a.settings.ImageCompress)
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.callPlugin(p, sdk.Command{Action: "open", Light: a.settings.LightTheme, Args: paths, Data: data})
}

// 旧版本接收启用的服务，新版本首次启动可从匿名管道导入旧设置。
func (a *app) sendTranslation(traceID, text, mode string) {
	p := a.plugins["translate"]
	if p == nil || a.storeBusy == "translate" {
		return
	}
	var ai Provider
	var data []byte
	if p.manifest.Capabilities.Settings {
		if !p.process.Running() {
			data, _ = json.Marshal(a.providers)
		}
	} else {
		providers := translationProviders(a.resolvedProviders())
		for _, service := range providers {
			if service.Kind == "openai-compatible" {
				ai = service
				break
			}
		}
		data, _ = json.Marshal(providers)
	}
	a.translationSeq++
	seq := a.translationSeq
	cmd := sdk.Command{TraceID: traceID, Action: "open", Light: a.settings.LightTheme, Args: []string{text, a.settings.TargetLang, mode}, Data: data}
	if mode == "settings" {
		cmd.Action = "settings"
	}
	// 调试启动后沿用已有的翻译状态轮询，只在依赖状态变化时重新取模型。
	var supplierState string
	var send func()
	send = func() {
		if a.quitting || a.translationSeq != seq || a.plugins["translate"] != p || a.storeBusy == "translate" && cmd.Action == "open" {
			return
		}
		request := cmd
		if request.Action != "status" {
			p.calls++
			p.pending++
		}
		go func() {
			ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
			defer cancel()
			r, err := p.process.Call(ctx, request)
			a.win.Update(func() {
				if request.Action != "status" {
					p.pending--
				}
				if a.quitting || a.plugins["translate"] != p || seq != a.translationSeq {
					return
				}
				if err != nil {
					a.notify("翻译插件：" + err.Error())
					return
				}
				if r.Settings {
					a.openFeatureModal("translate")
					return
				}
				if r.Visible || r.Busy && p.manifest.Capabilities.Settings {
					cmd = sdk.Command{TraceID: request.TraceID, Action: "status", Light: a.settings.LightTheme}
					if len(r.Data) > 0 && (ai.Configured || p.manifest.Capabilities.Settings) {
						var q aiRequest
						if json.Unmarshal(r.Data, &q) != nil {
							a.notify("翻译插件请求格式错误")
							return
						}
						if p.manifest.Capabilities.Settings {
							if q.ID == "manageSuppliers" || q.ID == "supplierHelp" {
								if q.ID == "manageSuppliers" && a.aiUnavailable() == "" {
									a.openPlugin(a.plugins[aiSupplierID], nil)
								} else if q.ID == "supplierHelp" {
									a.supplierHelp()
								}
								q.ID = "suppliers"
							}
							if q.ID == "suppliers" {
								supplierState = a.aiUnavailable()
								a.translationSuppliers(func(data []byte) { cmd.Data = data; send() })
								return
							}
							ai = Provider{Kind: "openai-compatible", Configured: q.SupplierID != "" && q.Model != "", SupplierID: q.SupplierID, Model: q.Model, UseSystemProxy: q.Proxy}
						}
						a.forwardAI(q, ai, func(progress aiProgress) {
							cmd.Data, _ = json.Marshal(progress)
							time.AfterFunc(80*time.Millisecond, func() { a.win.Update(send) })
						})
					} else {
						if supplierState != "" && supplierState != a.aiUnavailable() {
							supplierState = a.aiUnavailable()
							a.translationSuppliers(func(data []byte) { cmd.Data = data; send() })
							return
						}
						time.AfterFunc(350*time.Millisecond, func() { a.win.Update(send) })
					}
				}
			})
		}()
	}
	send()
}

// 截图前先等翻译浮窗隐藏，避免把浮窗截入冻结画面。
// 截图完全由插件提供，宿主不再保留内置回退。
func (a *app) startCapture() {
	if !a.settings.ScreenshotEnabled {
		return
	}
	if a.plugins["screenshot"] == nil {
		a.notify("截图插件未安装，请在插件商店安装")
		return
	}
	traceID := sdk.NewTraceID()
	p := a.plugins["translate"]
	if p == nil || !p.process.Running() {
		a.captureWithPlugin(traceID)
		return
	}
	light := a.settings.LightTheme
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 2*time.Second)
		defer cancel()
		_, err := p.process.Call(ctx, sdk.Command{TraceID: traceID, Action: "hide", Light: light})
		a.win.Update(func() {
			if err != nil {
				a.notify("收起翻译浮窗失败：" + err.Error())
				return
			}
			if !a.quitting && a.settings.ScreenshotEnabled {
				a.captureWithPlugin(traceID)
			}
		})
	}()
}

func (a *app) captureWithPlugin(traceID string) {
	p := a.plugins["screenshot"]
	if p == nil {
		a.notify("截图插件未安装，请在插件商店安装")
		return
	}
	if a.storeBusy == "screenshot" {
		return
	}
	p.calls++
	p.pending++
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		_, err := p.process.Call(ctx, sdk.Command{TraceID: traceID, Action: "open"})
		if err != nil {
			a.win.Update(func() {
				p.pending--
				if a.quitting || a.plugins["screenshot"] != p || !a.settings.ScreenshotEnabled {
					return
				}
				a.notify("截图插件不可用：" + err.Error())
			})
		}
	}()
}
