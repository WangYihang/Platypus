package devtools

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"testing"
)

func TestItem(t *testing.T) {
	it, err := Item(json.RawMessage(`{"item":"tool","tool":"python","version":"3.12.1","path":"/home/ann/.pyenv/versions/3.12.1","source":"pyenv","user":"ann","default":true}`))
	if err != nil || it.Type != "python" || it.User != "ann" || it.Name != "/home/ann/.pyenv/versions/3.12.1 python 3.12.1" || len(it.Flags) != 0 {
		t.Fatalf("item = %+v, %v", it, err)
	}
	if tool := it.Item.(*Tool); tool.Version != "3.12.1" || tool.Source != "pyenv" || !tool.Default {
		t.Errorf("tool = %+v", tool)
	}
	if _, err := Item(json.RawMessage(`{"tool":5}`)); err == nil {
		t.Error("a tool without a name was read")
	}
}

func TestTools_AreThoseOfTheCollector(t *testing.T) {
	src, err := os.ReadFile("../../examples/plugins/system/sys-devtools-linux/src/tools.rs")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^        name: "([a-z]+)",$`).FindAllStringSubmatch(string(src), -1) {
		names = append(names, m[1])
	}
	if !slices.Equal(names, Tools) {
		t.Errorf("collector: %v\nserver: %v", names, Tools)
	}
}
