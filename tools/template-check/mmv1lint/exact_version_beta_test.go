package mmv1lint

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

const exactVersionBetaMessage = "use `min_version: beta` instead of `exact_version: beta`, which also excludes the field from versions above beta; pair it with an `exact_version: ga` definition if the GA field differs"

func TestExactVersionBeta(t *testing.T) {
	tests := []struct {
		name         string
		files        []ChangedFile
		wantFindings []Finding
		wantErr      bool
	}{
		{
			name: "newly added beta-only field fails",
			files: []ChangedFile{
				{
					Path: "mmv1/products/foo/Bar.yaml",
					Before: []byte(`name: Bar
properties:
  - name: existing
    type: String
`),
					After: []byte(`name: Bar
properties:
  - name: existing
    type: String
  - name: betaOnly
    type: String
    exact_version: beta
`),
				},
			},
			wantFindings: []Finding{
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/Bar.yaml",
					LineNum: 7,
					Line:    "    exact_version: beta",
					Message: exactVersionBetaMessage,
				},
			},
		},
		{
			name: "newly split ga and beta definitions flag only the beta definition",
			files: []ChangedFile{
				{
					Path: "mmv1/products/foo/Service.yaml",
					Before: []byte(`name: Service
properties:
  - name: metadata
    type: KeyValuePairs
    description: Metadata for the service.
`),
					After: []byte(`name: Service
properties:
  - name: metadata
    api_name: annotations
    type: KeyValuePairs
    exact_version: ga
    description: Metadata for the service.
  - name: metadata
    type: KeyValuePairs
    exact_version: beta
    description: Metadata for the service.
`),
				},
			},
			wantFindings: []Finding{
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/Service.yaml",
					LineNum: 10,
					Line:    "    exact_version: beta",
					Message: exactVersionBetaMessage,
				},
			},
		},
		{
			name: "nested properties, item_type, quoted, and flow-style settings fail",
			files: []ChangedFile{
				{
					Path: "mmv1/products/foo/Bar.yaml",
					Before: []byte(`name: Bar
properties:
  - name: parent
    type: NestedObject
    properties:
      - name: child
        type: String
  - name: list
    type: Array
    item_type:
      type: NestedObject
      properties:
        - name: inner
          type: String
`),
					After: []byte(`name: Bar
properties:
  - name: parent
    type: NestedObject
    properties:
      - name: child
        type: String
        exact_version: 'beta'
  - name: list
    type: Array
    item_type:
      type: NestedObject
      properties:
        - name: inner
          type: String
          exact_version: "beta"
  - {name: flow, type: String, exact_version: beta}
`),
				},
			},
			wantFindings: []Finding{
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/Bar.yaml",
					LineNum: 8,
					Line:    "        exact_version: 'beta'",
					Message: exactVersionBetaMessage,
				},
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/Bar.yaml",
					LineNum: 16,
					Line:    `          exact_version: "beta"`,
					Message: exactVersionBetaMessage,
				},
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/Bar.yaml",
					LineNum: 17,
					Line:    "  - {name: flow, type: String, exact_version: beta}",
					Message: exactVersionBetaMessage,
				},
			},
		},
		{
			name: "switching min_version: beta to exact_version: beta fails",
			files: []ChangedFile{
				{
					Path: "mmv1/products/foo/Bar.yaml",
					Before: []byte(`name: Bar
properties:
  - name: field
    type: String
    min_version: beta
`),
					After: []byte(`name: Bar
properties:
  - name: field
    type: String
    exact_version: beta
`),
				},
			},
			wantFindings: []Finding{
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/Bar.yaml",
					LineNum: 5,
					Line:    "    exact_version: beta",
					Message: exactVersionBetaMessage,
				},
			},
		},
		{
			name: "new or untracked file with Before == nil catches exact_version: beta",
			files: []ChangedFile{
				{
					Path:   "mmv1/products/foo/New.yaml",
					Before: nil,
					After: []byte(`name: New
parameters:
  - name: region
    type: String
    exact_version: beta
`),
				},
			},
			wantFindings: []Finding{
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/New.yaml",
					LineNum: 5,
					Line:    "    exact_version: beta",
					Message: exactVersionBetaMessage,
				},
			},
		},
		{
			name: "aliased values are flagged where used and anchored fields are reported once",
			files: []ChangedFile{
				{
					Path: "mmv1/products/foo/Bar.yaml",
					After: []byte(`name: Bar
properties:
  - name: first
    type: String
    exact_version: &ver beta
  - name: second
    type: String
    exact_version: *ver
  - &shared
    name: third
    type: String
    exact_version: beta
  - <<: *shared
    name: fourth
`),
				},
			},
			wantFindings: []Finding{
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/Bar.yaml",
					LineNum: 5,
					Line:    "    exact_version: &ver beta",
					Message: exactVersionBetaMessage,
				},
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/Bar.yaml",
					LineNum: 8,
					Line:    "    exact_version: *ver",
					Message: exactVersionBetaMessage,
				},
				{
					Rule:    "exact-version-beta",
					File:    "mmv1/products/foo/Bar.yaml",
					LineNum: 12,
					Line:    "    exact_version: beta",
					Message: exactVersionBetaMessage,
				},
			},
		},
		{
			name: "min_version: beta, exact_version: ga, comments, and descriptions pass",
			files: []ChangedFile{
				{
					Path: "mmv1/products/foo/Bar.yaml",
					After: []byte(`name: Bar
# exact_version: beta
description: |
  Prefer min_version: beta over exact_version: beta.
properties:
  - name: betaOnly
    type: String
    min_version: beta
  - name: gaOnly
    type: String
    exact_version: ga # not exact_version: beta
  - name: note
    type: String
    description: "exact_version: beta"
`),
				},
			},
		},
		{
			name: "pre-existing exact_version: beta is ignored across sibling insert, reorder, and edits",
			files: []ChangedFile{
				{
					Path: "mmv1/products/foo/Bar.yaml",
					Before: []byte(`name: Bar
properties:
  - name: version
    type: Enum
    exact_version: beta
    required: false
  - name: version
    type: Enum
    exact_version: ga
    required: true
`),
					After: []byte(`name: Bar
properties:
  - name: inserted
    type: String
  - name: version
    type: Enum
    exact_version: ga
    required: true
  - name: version
    type: Enum
    description: Updated.
    exact_version: "beta"
    required: false
`),
				},
			},
		},
		{
			name: "replacing exact_version: beta with min_version: beta passes",
			files: []ChangedFile{
				{
					Path: "mmv1/products/foo/Bar.yaml",
					Before: []byte(`name: Bar
properties:
  - name: field
    type: String
    exact_version: ga
  - name: field
    type: String
    exact_version: beta
`),
					After: []byte(`name: Bar
properties:
  - name: field
    type: String
    exact_version: ga
  - name: field
    type: String
    min_version: beta
`),
				},
			},
		},
		{
			name: "non-product YAML and .yml files are ignored",
			files: []ChangedFile{
				{
					Path:  "docs/example.yaml",
					After: []byte("properties:\n  - name: foo\n    exact_version: beta\n"),
				},
				{
					Path:  "mmv1/products/foo/Bar.yml",
					After: []byte("properties:\n  - name: foo\n    exact_version: beta\n"),
				},
			},
		},
		{
			name: "invalid YAML returns an error",
			files: []ChangedFile{
				{
					Path:  "mmv1/products/foo/Broken.yaml",
					After: []byte("properties:\n  - [unclosed\n"),
				},
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := exactVersionBetaRule.Check(tc.files)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (findings: %+v)", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.wantFindings, got); diff != "" {
				t.Errorf("findings mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
