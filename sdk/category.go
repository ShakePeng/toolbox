package sdk

import (
	_ "embed"
	"encoding/json"
)

const (
	CategoryProductivity = "productivity"
	CategoryDeveloper    = "developer"
	CategorySearch       = "search"
	CategoryAI           = "ai"
	CategoryImage        = "image"
	CategorySystem       = "system"
	CategoryText         = "text"
	CategoryFile         = "file"
	CategoryMedia        = "media"
	CategoryNetwork      = "network"
	CategoryOther        = "other"
)

// 与打包工具共享分类白名单，数组顺序就是界面展示顺序。
//
//go:embed categories.json
var categoryData []byte

type Category struct{ ID, Name string }

var Categories []Category

func init() {
	if err := json.Unmarshal(categoryData, &Categories); err != nil {
		panic(err)
	}
}

// CategoryID 只在展示时补齐旧清单，避免改变安装包校验所需的原始字段。
func (m Manifest) CategoryID() string {
	if m.Category != "" {
		return m.Category
	}
	switch m.ID {
	case "translate", "vscode", "trae", "fork":
		return CategoryProductivity
	case "file-diff":
		return CategoryDeveloper
	case "web-search":
		return CategorySearch
	case "ai-chat":
		return CategoryAI
	case "screenshot", "image-compress":
		return CategoryImage
	}
	return CategoryOther
}
