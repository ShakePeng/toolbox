package main

import (
	"strings"

	"github.com/egoist/mygo"
)

const deepSeekChatURL = "https://chat.deepseek.com/"

// showChatWeb 用内嵌网页打开 DeepSeek 对话页。
// 页面来自第三方，按不可信页面处理；登录态由系统 WebView 持久化。
func (a *app) showChatWeb() {
	mygo.App.Dock.Show()
	if a.chatWeb != nil {
		if a.chatWeb.IsMinimized() {
			a.chatWeb.Restore()
		}
		a.chatWeb.Show()
		a.chatWeb.Focus()
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "AI 快问", URL: deepSeekChatURL, Width: 1180, Height: 800, MinWidth: 480, MinHeight: 360, StateKey: "ai-chat-web",
		Page: mygo.PageOptions{Untrusted: true, SwipeNavigation: true},
	})
	a.chatWeb = w
	// 不可信页面默认禁止跨源跳转，DeepSeek 的登录和本站跳转需要放行 http(s)。
	w.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
		if !strings.HasPrefix(e.URL, "https://") && !strings.HasPrefix(e.URL, "http://") {
			e.PreventDefault()
		}
	})
	w.OnClosed(func() {
		a.chatWeb = nil
		if !a.quitting {
			a.hideUnusedDock()
		}
	})
	w.Show()
	w.Focus()
}
