package sdk

import "testing"

func TestCategories(t *testing.T) {
	ids := []string{CategoryProductivity, CategoryDeveloper, CategorySearch, CategoryAI, CategoryImage, CategorySystem, CategoryText, CategoryFile, CategoryMedia, CategoryNetwork, CategoryOther}
	if len(Categories) != len(ids) {
		t.Fatal("分类清单和常量不一致")
	}
	m := Manifest{ID: "demo", Name: "示例", Keyword: "demo", APIVersion: APIVersion}
	if m.CategoryID() != CategoryOther {
		t.Fatal("未分类插件应归入其他")
	}
	for i, id := range ids {
		m.Category = id
		if Categories[i].ID != id || Categories[i].Name == "" || m.Validate() != nil || m.CategoryID() != id {
			t.Fatal("分类无效", id)
		}
	}
	m.Category = "custom"
	if m.Validate() == nil {
		t.Fatal("不应接受自定义分类")
	}
}
