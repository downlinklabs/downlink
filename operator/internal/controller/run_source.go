package controller

import (
	"slices"

	wfv1 "github.com/argoproj/argo-workflows/v3/pkg/apis/workflow/v1alpha1"
	downlinkv1alpha1 "github.com/downlinklabs/downlink/operator/api/v1alpha1"
	builderpkg "github.com/downlinklabs/downlink/operator/pkg/builder"
)

func resolveRunSource(workflow *wfv1.Workflow) *downlinkv1alpha1.RunSource {
	sourceType := workflow.Annotations[builderpkg.SourceTypeAnnotation]
	if sourceType == "" {
		return nil
	}
	return &downlinkv1alpha1.RunSource{
		Type:     downlinkv1alpha1.SourceType(sourceType),
		Revision: resolveRevision(workflow),
	}
}

func resolveRevision(workflow *wfv1.Workflow) string {
	if classifyFetchFailure(workflow) != nil {
		return ""
	}
	if reported := fetchReportedRevision(workflow); reported != "" {
		return reported
	}
	if hasPodNode(workflow) {
		return workflow.Annotations[builderpkg.SourceRevisionAnnotation]
	}
	return ""
}

func fetchReportedRevision(workflow *wfv1.Workflow) string {
	nodeIDs := make([]string, 0, len(workflow.Status.Nodes))
	for id := range workflow.Status.Nodes {
		nodeIDs = append(nodeIDs, id)
	}
	slices.Sort(nodeIDs)
	for _, id := range nodeIDs {
		outputs := workflow.Status.Nodes[id].Outputs
		if outputs == nil {
			continue
		}
		for _, parameter := range outputs.Parameters {
			if parameter.Name == builderpkg.SourceRevisionParameter && parameter.Value != nil && parameter.Value.String() != "" {
				return parameter.Value.String()
			}
		}
	}
	return ""
}

func hasPodNode(workflow *wfv1.Workflow) bool {
	for _, node := range workflow.Status.Nodes {
		if node.Type == wfv1.NodeTypePod {
			return true
		}
	}
	return false
}
