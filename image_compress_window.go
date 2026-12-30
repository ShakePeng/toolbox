package main

// afterImageCompressToggle 同步启动器命令；关闭时连已打开的窗口一起收起。
func (a *app) afterImageCompressToggle() {
	if err := a.persist(); err != nil {
		a.toast("保存失败：" + err.Error())
		return
	}
	if !a.settings.ImageCompress.Enabled {
		a.hideTool("image-compress")
	}
	if a.launcher != nil {
		a.launcher.sourcesChanged()
	}
	if a.settings.ImageCompress.Enabled {
		a.toast("图片压缩已开启")
	} else {
		a.toast("图片压缩已关闭，触发词已停用")
	}
}
