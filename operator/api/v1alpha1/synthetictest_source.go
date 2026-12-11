package v1alpha1

type SourceType string

const (
	SourceTypeInline SourceType = "inline"
	SourceTypeGit    SourceType = "git"
	SourceTypeBucket SourceType = "bucket"
	SourceTypeOCI    SourceType = "oci"
)

const (
	ConditionSourceSupported    = "SourceSupported"
	ReasonSupported             = "Supported"
	ReasonUnsupportedSourceType = "UnsupportedSourceType"
)

func (s SyntheticTestSource) Type() SourceType {
	switch {
	case s.Inline != "":
		return SourceTypeInline
	case s.Git != nil:
		return SourceTypeGit
	case s.Bucket != nil:
		return SourceTypeBucket
	case s.OCI != nil:
		return SourceTypeOCI
	default:
		return ""
	}
}
