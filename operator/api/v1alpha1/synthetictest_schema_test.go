package v1alpha1_test

import (
	"os"
	"regexp"
	"testing"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	sigsyaml "sigs.k8s.io/yaml"
)

var credentialValueName = regexp.MustCompile(`(?i)password|token|key|secret`)

var credentialReferenceFields = map[string]bool{"secretRef": true, "pullSecrets": true}

func TestSourceSchemaHoldsNoCredentialValues(t *testing.T) {
	raw, err := os.ReadFile("../../config/crd/bases/downlinklabs.io_synthetictests.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := sigsyaml.Unmarshal(raw, &crd); err != nil {
		t.Fatal(err)
	}
	source := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["spec"].Properties["source"]

	for _, sourceType := range []string{"git", "bucket", "oci"} {
		schema, ok := source.Properties[sourceType]
		if !ok {
			t.Fatalf("source type %q missing from schema", sourceType)
		}
		for name, prop := range schema.Properties {
			if credentialReferenceFields[name] {
				assertOnlyNameReference(t, sourceType+"."+name, prop)
				continue
			}
			if credentialValueName.MatchString(name) {
				t.Errorf("%s.%s looks like a credential value; reference a Secret instead", sourceType, name)
			}
		}
	}
}

func assertOnlyNameReference(t *testing.T, path string, prop apiextensionsv1.JSONSchemaProps) {
	t.Helper()
	if prop.Items != nil && prop.Items.Schema != nil {
		prop = *prop.Items.Schema
	}
	for name := range prop.Properties {
		if name != "name" {
			t.Errorf("%s has field %q; credential references must only name a Secret", path, name)
		}
	}
}
