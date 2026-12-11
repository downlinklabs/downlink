package v1alpha1

import "testing"

func TestSyntheticTestSourceType(t *testing.T) {
	cases := []struct {
		name   string
		source SyntheticTestSource
		want   SourceType
	}{
		{"inline", SyntheticTestSource{Inline: "x"}, SourceTypeInline},
		{"git", SyntheticTestSource{Git: &GitSource{}}, SourceTypeGit},
		{"bucket", SyntheticTestSource{Bucket: &BucketSource{}}, SourceTypeBucket},
		{"oci", SyntheticTestSource{OCI: &OCISource{}}, SourceTypeOCI},
		{"none", SyntheticTestSource{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.source.Type(); got != tc.want {
				t.Errorf("Type() = %q, want %q", got, tc.want)
			}
		})
	}
}
