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
	data, err := json.Marshal(a.settings.ImageCompress)
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.callPlugin(p, sdk.Command{Action: "open", Light: a.settings.LightTheme, Args: paths, Data: data})
}

// 只通过匿名管道发送已启用的翻译服务，不缓存原文和凭据到重载参数。
func (a *app) sendTranslation(traceID, text, mode string) {
	p := a.plugins["translate"]
	if p == nil || a.storeBusy == "translate" {
		return
	}
	data, err := json.Marshal(translationProviders(a.resolvedProviders()))
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.translationSeq++
	seq := a.translationSeq
	cmd := sdk.Command{TraceID: traceID, Action: "open", Light: a.settings.LightTheme, Args: []string{text, a.settings.TargetLang, mode}, Data: data}
	var send func()
	send = func() {
		if a.quitting || a.translationSeq != seq || a.plugins["translate"] != p || a.storeBusy == "translate" && cmd.Action == "open" {
			return
		}
		request := cmd
		if request.Action == "open" {
			p.calls++
			p.pending++
		}
		go func() {
			ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
			defer cancel()
			r, err := p.process.Call(ctx, request)
			a.win.Update(func() {
				if request.Action == "open" {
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
				if r.Visible {
					cmd = sdk.Command{TraceID: request.TraceID, Action: "status", Light: a.settings.LightTheme}
					time.AfterFunc(350*time.Millisecond, func() { a.win.Update(send) })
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
