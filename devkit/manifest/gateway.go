// Package manifest generates deployment metadata, not the runtime model catalog.
package manifest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"gopkg.in/yaml.v3"

	sdk "github.com/DevilGenius/airgate-sdk/sdkgo"
)

// GatewayMetadata deliberately excludes model discovery, billing and execution.
type GatewayMetadata interface {
	Info() sdk.PluginInfo
	Platform() string
	Routes() []sdk.RouteDefinition
}

type document struct {
	ID             string        `yaml:"id"`
	Name           string        `yaml:"name"`
	Version        string        `yaml:"version"`
	Description    string        `yaml:"description"`
	Author         string        `yaml:"author"`
	Type           string        `yaml:"type"`
	MinCoreVersion string        `yaml:"min_core_version"`
	Dependencies   []string      `yaml:"dependencies"`
	Config         []configField `yaml:"config,omitempty"`
	Widgets        []widget      `yaml:"frontend_widgets,omitempty"`
	Gateway        struct {
		Platform     string        `yaml:"platform"`
		Mode         string        `yaml:"mode"`
		Routes       []route       `yaml:"routes,omitempty"`
		AccountTypes []accountType `yaml:"account_types,omitempty"`
	} `yaml:"gateway"`
}

type route struct{ Method, Path, Description string }
type widget struct {
	Slot      string
	EntryFile string `yaml:"entry_file"`
	Title     string
}
type accountType struct {
	Key, Label, Description string
	Fields                  []field `yaml:"fields,omitempty"`
}
type field struct {
	Key, Label, Type string
	Required         bool
	Placeholder      string `yaml:"placeholder,omitempty"`
}
type configField struct {
	Key         string
	Label       string `yaml:"label,omitempty"`
	Type        string
	Default     string `yaml:"default,omitempty"`
	Description string `yaml:"description,omitempty"`
	Placeholder string `yaml:"placeholder,omitempty"`
	Required    bool
	Options     []sdk.ConfigOption `yaml:"options,omitempty"`
}

func Gateway(plugin GatewayMetadata, mode, minCoreVersion string, dependencies []string) ([]byte, error) {
	info := plugin.Info()
	d := document{ID: info.ID, Name: info.Name, Version: info.Version, Description: info.Description, Author: info.Author, Type: string(info.Type), MinCoreVersion: minCoreVersion, Dependencies: dependencies}
	d.Gateway.Platform, d.Gateway.Mode = plugin.Platform(), mode
	for _, c := range info.ConfigSchema {
		d.Config = append(d.Config, configField{c.Key, c.Label, c.Type, c.Default, c.Description, c.Placeholder, c.Required, c.Options})
	}
	for _, w := range info.FrontendWidgets {
		d.Widgets = append(d.Widgets, widget{w.Slot, w.EntryFile, w.Title})
	}
	for _, r := range plugin.Routes() {
		d.Gateway.Routes = append(d.Gateway.Routes, route{r.Method, r.Path, r.Description})
	}
	for _, a := range info.AccountTypes {
		item := accountType{Key: a.Key, Label: a.Label, Description: a.Description}
		for _, f := range a.Fields {
			item.Fields = append(item.Fields, field{f.Key, f.Label, f.Type, f.Required, f.Placeholder})
		}
		d.Gateway.AccountTypes = append(d.Gateway.AccountTypes, item)
	}
	var out bytes.Buffer
	out.WriteString("# 本文件由 backend/cmd/genmanifest 自动生成，请勿手工修改。\n\n")
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// GatewayPath is called by the generator in backend/cmd/genmanifest, independent of cwd.
func GatewayPath() (string, error) {
	_, file, _, ok := runtime.Caller(1)
	if !ok || !filepath.IsAbs(file) {
		return "", fmt.Errorf("cannot resolve generator source path")
	}
	return filepath.Join(filepath.Dir(file), "../../..", "plugin.yaml"), nil
}

func Write(path func() (string, error), render func() ([]byte, error)) error {
	file, err := path()
	if err != nil {
		return err
	}
	content, err := render()
	if err != nil {
		return err
	}
	return os.WriteFile(file, content, 0o644)
}
