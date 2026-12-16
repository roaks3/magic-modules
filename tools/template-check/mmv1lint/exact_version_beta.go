package mmv1lint

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

const exactVersionBetaRuleName = "exact-version-beta"

var exactVersionBetaRule = Rule{
	Name: exactVersionBetaRuleName,
	Pathspecs: []string{
		"mmv1/products/*.yaml",
	},
	Check: checkExactVersionBeta,
}

// exactVersionBetaEntry records an `exact_version: beta` setting, keyed by the
// YAML path of the field that declares it.
type exactVersionBetaEntry struct {
	path string
	line int
}

func checkExactVersionBeta(files []ChangedFile) ([]Finding, error) {
	var findings []Finding
	for _, f := range files {
		if !strings.HasPrefix(f.Path, "mmv1/products/") || !strings.HasSuffix(f.Path, ".yaml") {
			continue
		}
		if len(bytes.TrimSpace(f.After)) == 0 {
			continue
		}

		afterEntries, err := parseExactVersionBeta(f.After)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", f.Path, err)
		}
		if len(afterEntries) == 0 {
			continue
		}

		var beforeEntries []exactVersionBetaEntry
		if len(bytes.TrimSpace(f.Before)) > 0 {
			beforeEntries, err = parseExactVersionBeta(f.Before)
			if err != nil {
				return nil, fmt.Errorf("parse %s (before): %w", f.Path, err)
			}
		}

		afterLines := strings.Split(string(f.After), "\n")
		for _, e := range filterAddedItems(beforeEntries, afterEntries, f.Before, f.After,
			func(e exactVersionBetaEntry) string { return e.path },
			func(e exactVersionBetaEntry) int { return e.line },
		) {
			lineText := ""
			if e.line > 0 && e.line <= len(afterLines) {
				lineText = afterLines[e.line-1]
			}
			findings = append(findings, Finding{
				Rule:    exactVersionBetaRuleName,
				File:    f.Path,
				LineNum: e.line,
				Line:    lineText,
				Message: "use `min_version: beta` instead of `exact_version: beta`, which also excludes the field from versions above beta; pair it with an `exact_version: ga` definition if the GA field differs",
			})
		}
	}
	return findings, nil
}

func parseExactVersionBeta(data []byte) ([]exactVersionBetaEntry, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var entries []exactVersionBetaEntry
	walkYAMLExactVersionBeta(&doc, "", &entries)
	return entries, nil
}

// walkYAMLExactVersionBeta collects `exact_version: beta` settings. Aliased
// values are resolved, but aliased nodes are not walked, so a setting inside an
// anchored node is reported once, at the anchor.
func walkYAMLExactVersionBeta(node *yaml.Node, path string, out *[]exactVersionBetaEntry) {
	if node == nil {
		return
	}

	switch node.Kind {
	case yaml.DocumentNode:
		for _, child := range node.Content {
			walkYAMLExactVersionBeta(child, path, out)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			k := node.Content[i]
			v := node.Content[i+1]
			if k.Value == "exact_version" {
				if val := unwrapAlias(v); val != nil && val.Kind == yaml.ScalarNode && val.Value == "beta" {
					*out = append(*out, exactVersionBetaEntry{
						path: path,
						line: k.Line,
					})
				}
				continue
			}
			childPath := k.Value
			if path != "" {
				childPath = path + "." + k.Value
			}
			walkYAMLExactVersionBeta(v, childPath, out)
		}
	case yaml.SequenceNode:
		for idx, item := range node.Content {
			var itemPath string
			if name, ok := mappingScalarField(item, "name"); ok {
				itemPath = fmt.Sprintf("%s[%s]", path, name)
			} else {
				itemPath = fmt.Sprintf("%s[%d]", path, idx)
			}
			walkYAMLExactVersionBeta(item, itemPath, out)
		}
	}
}
