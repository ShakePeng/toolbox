package main

import (
	"github.com/egoist/mygo/ui"
	"slices"
)

// providerDraft 是 Provider 编辑弹窗的工作副本。
type providerDraft struct {
	suppliers      []supplierInfo
	loading        bool
	loadErr        string
	idx            int
	ID             string
	Name           string
	Kind           string
	Enabled        bool
	UseSystemProxy bool
	BaseURL        string
	Model          string
	SupplierID     string
	AppID          string
	Secret         string
	APIKey         string
}

func newDraft(idx int, p Provider) *providerDraft {
	return &providerDraft{
		idx:            idx,
		ID:             p.ID,
		Name:           p.Name,
		Kind:           p.Kind,
		Enabled:        p.Enabled,
		UseSystemProxy: p.UseSystemProxy,
		BaseURL:        p.BaseURL,
		Model:          p.Model,
		SupplierID:     p.SupplierID,
		AppID:          p.Credentials["appId"],
		Secret:         p.Credentials["secret"],
		APIKey:         p.Credentials["apiKey"],
	}
}

func (d *providerDraft) credentials() map[string]string {
	m := map[string]string{}
	switch d.Kind {
	case "baidu":
		if d.AppID != "" {
			m["appId"] = d.AppID
		}
		if d.Secret != "" {
			m["secret"] = d.Secret
		}
	case "google":
		if d.APIKey != "" {
			m["apiKey"] = d.APIKey
		}
	}
	return m
}

func (a *app) openProvider(i int) {
	// 从翻译配置弹窗里点「配置」进来时先关掉弹窗，避免两层 Modal 叠在一起；
	// 服务商编辑完保存/关闭后会回到功能中心。
	a.configModal = ""
	d := newDraft(i, a.providers[i])
	if d.Kind == "openai-compatible" {
		a.loadSuppliers(d)
	}
	a.draft = d
}

// ensureDraftSupplier 校正草稿里的供应商和模型，保证下拉有合法选中值。
func (a *app) ensureDraftSupplier(d *providerDraft) {
	suppliers := d.suppliers
	if len(suppliers) == 0 {
		d.SupplierID = ""
		return
	}
	valid := false
	for _, supplier := range suppliers {
		if supplier.ID == d.SupplierID {
			valid = true
			if !slices.Contains(supplier.Models, d.Model) {
				d.Model = ""
			}
			if d.Model == "" && len(supplier.Models) > 0 {
				d.Model = supplier.Models[0]
			}
			break
		}
	}
	if !valid {
		d.SupplierID = suppliers[0].ID
		if len(suppliers[0].Models) > 0 {
			d.Model = suppliers[0].Models[0]
		} else {
			d.Model = ""
		}
	}
}

func (a *app) closeProvider() {
	a.draft = nil
}

func (a *app) saveProvider(test bool) {
	d := a.draft
	if d == nil {
		return
	}
	p := &a.providers[d.idx]
	p.Enabled = d.Enabled
	p.UseSystemProxy = d.UseSystemProxy
	p.Model = d.Model
	if d.Kind == "openai-compatible" {
		// 地址和密钥统一由 AI 供应商提供，不再存在 Provider 里。
		p.SupplierID = d.SupplierID
		p.BaseURL = ""
		p.Credentials = map[string]string{}
	} else {
		p.BaseURL = d.BaseURL
		p.Credentials = d.credentials()
	}
	p.Configured = providerConfigured(*p)
	if err := a.persist(); err != nil {
		a.toast("保存失败：" + err.Error())
		return
	}
	name := d.Name
	a.closeProvider()
	if test {
		a.testProvider(d.idx)
	} else {
		a.toast(name + "：配置已保存")
	}
}

func (a *app) providerModal(c *ui.Context) {
	if a.draft == nil {
		return
	}
	d := a.draft
	open := true
	body := func() {
		// Modal 自带面板背景和圆角，这里只排内容，避免再画一层卡片形成双层遮罩。
		ui.Column(c).Width(480).Gap(12).Children(func() {
			if settingsHeader(c, "provider", d.Name, "关闭") {
				open = false
			}
			_, h := c.Size()
			ui.Scroll(c).MaxHeight(h - 220).Children(func() {
				ui.Column(c).Gap(12).Children(func() {
					// 字段
					ui.Column(c).Gap(14).Children(func() {
						switch d.Kind {
						case "baidu":
							a.modalField(c, "App ID", &d.AppID, "")
							a.modalField(c, "App 密钥", &d.Secret, "")
						case "google":
							a.modalField(c, "Google API Key", &d.APIKey, "")
						case "openai-compatible":
							a.aiTranslationFields(c, d)
						}
					})

					// 申请指引放在字段附近，用户不用离开配置流程去猜所需凭证。
					a.providerCredentialGuide(c, d.Kind)

					// 走系统代理
					ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(10, 0).BorderColor(colLine).BorderWidth(0, 0, 1, 0).Children(func() {
						ui.Column(c).Grow(1).Gap(3).Children(func() {
							ui.Text(c, "走系统代理").FontSize(13)
							ui.Text(c, "默认关闭；仅海外服务无法直连时再按需开启。").FontSize(11).TextColor(colTextMuted)
						})
						ui.Switch(c, &d.UseSystemProxy).Label("走系统代理")
					})

					// 提示
					hint := "空字段表示未配置；已保存的凭据会直接回显。填写新值会覆盖本机配置中的旧值。"
					if d.Kind == "openai-compatible" {
						hint = "AI 翻译由 AI 供应商插件执行，密钥由该插件管理。"
					}
					ui.Row(c).Padding(12).Radius(10).Background(ui.RGBA(255, 255, 255, 0.04)).Children(func() {
						ui.Text(c, hint).FontSize(11).TextColor(colTextMuted)
					})

				})
			})
			// 动作
			ui.Row(c).AlignItems(ui.Center).Gap(18).Children(func() {
				ui.Checkbox(c, &d.Enabled, "保存后启用此服务")
				ui.Spacer(c)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if secondaryBtn(c, "取消").Clicked() {
						a.closeProvider()
					}
					disabled := d.Kind == "openai-compatible" && (d.loading || d.Model == "" || d.SupplierID == "" || a.aiUnavailable() != "" || d.loadErr != "")
					if secondaryBtn(c, "保存并测试").Disabled(disabled).Clicked() {
						a.saveProvider(true)
					}
					if primaryBtn(c, "保存配置").Disabled(disabled).Clicked() {
						a.saveProvider(false)
					}
				})
			})
		})
	}
	ui.Modal(c, &open, body)
	if !open {
		a.closeProvider()
	}
}

// aiTranslationFields 是 AI 翻译的配置：从 AI供应商 里选择已启用的供应商
// 和模型。
func (a *app) aiTranslationFields(c *ui.Context, d *providerDraft) {
	if reason := a.aiUnavailable(); reason != "" {
		ui.Text(c, reason).FontSize(13).TextColor(colTextSoft)
		if a.storeBusy == aiSupplierID {
			return
		}
		if project := a.aiDebugTarget(); project != nil {
			label := "前往插件开发"
			if project.cancel == nil {
				label = "调试官方插件"
			}
			if ghostBtn(c, label).Disabled(a.storeBusy != "").Clicked() {
				a.draft = nil
				a.featureModal = ""
				a.section = "custom"
				if project.cancel == nil {
					a.pickProject(project.Dir, true)
				}
			}
			return
		}
		if a.plugins[aiSupplierID] == nil || a.pluginEnabled(aiSupplierID) {
			if ghostBtn(c, "前往插件商店").Clicked() {
				a.draft = nil
				a.featureModal = ""
				a.storePage.query = "AI 供应商"
				if a.plugins[aiSupplierID] != nil {
					a.storePage.query = "划词翻译"
				}
				a.storePage.filter = ""
				a.section = "store"
			}
		} else if ghostBtn(c, "启用 AI 供应商").Clicked() {
			a.setPluginEnabled(aiSupplierID, true)
			a.loadSuppliers(d)
		}
		return
	}
	if d.loading {
		ui.Text(c, "正在读取供应商…")
		return
	}
	suppliers := d.suppliers
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		if ghostBtn(c, "管理供应商").Clicked() {
			a.openPlugin(a.plugins[aiSupplierID], nil)
		}
		if ghostBtn(c, "刷新列表").Clicked() {
			a.loadSuppliers(d)
		}
	})
	if d.loadErr != "" {
		ui.Text(c, d.loadErr).TextColor(colDanger)
		return
	}
	if len(suppliers) == 0 {
		ui.Text(c, "还没有启用的 AI 供应商").FontSize(12)
		return
	}
	names := make([]string, 0, len(suppliers))
	current := ""
	for _, supplier := range suppliers {
		names = append(names, supplier.Name)
		if supplier.ID == d.SupplierID {
			current = supplier.Name
		}
	}
	ui.Column(c).Gap(8).Children(func() {
		ui.Text(c, "供应商").FontSize(11).TextColor(colTextSoft)
		if ui.Select(c, &current, names).Changed() {
			for _, supplier := range suppliers {
				if supplier.Name != current {
					continue
				}
				d.SupplierID = supplier.ID
				d.Model = ""
				if len(supplier.Models) > 0 {
					d.Model = supplier.Models[0]
				}
				break
			}
		}
	})

	var models []string
	for _, supplier := range suppliers {
		if supplier.ID == d.SupplierID {
			models = supplier.Models
			break
		}
	}
	ui.Column(c).Gap(8).Children(func() {
		ui.Text(c, "模型").FontSize(11).TextColor(colTextSoft)
		if len(models) == 0 {
			ui.Text(c, "这个供应商还没有模型，请在 AI 供应商插件中获取模型。").
				FontSize(11).TextColor(colTextMuted)
			return
		}
		ui.Select(c, &d.Model, models)
	})
}

func (a *app) modalField(c *ui.Context, label string, val *string, placeholder string) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(112).FontSize(14)
		ui.TextInput(c.Key(label), val).Placeholder(placeholder).Label(label).Height(36).Grow(1).MinWidth(0)
	})
}

// providerCredentialGuide 给出各服务实际使用的凭证类型与官方申请入口。
// Google 用的是 Translation Basic 的 API Key，不引导用户创建服务账号 JSON。
func (a *app) providerCredentialGuide(c *ui.Context, kind string) {
	var title, steps, linkLabel, url string
	switch kind {
	case "baidu":
		title = "需要：APP ID 和密钥"
		steps = "登录百度翻译开放平台，注册开发者并开通通用文本翻译；在管理控制台创建应用后，将 APP ID 和密钥填入上方。"
		linkLabel = "打开百度翻译接入指南"
		url = "https://fanyi-api.baidu.com/doc/23"
	case "google":
		title = "需要：Google Cloud API Key"
		steps = "在 Google Cloud 创建项目、启用结算和 Cloud Translation API；进入“凭据”页创建 API Key，建议仅允许 Cloud Translation API。"
		linkLabel = "打开 Google Cloud 凭据页"
		url = "https://console.cloud.google.com/apis/credentials"
	default:
		return
	}
	ui.Column(c).Gap(6).Padding(12, 14).Radius(10).
		Background(ui.RGBA(255, 255, 255, 0.035)).Border(1, colLine).Children(func() {
		ui.Text(c, title).FontSize(12).Bold().TextColor(colTextSoft)
		ui.Text(c, steps).FontSize(11).TextColor(colTextMuted).LineHeight(1.5)
		ui.Link(c, linkLabel, url).FontSize(12)
	})
}
