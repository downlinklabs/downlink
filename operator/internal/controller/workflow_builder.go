package controller

import "github.com/downlinklabs/downlink/operator/pkg/builder"

// WorkflowBuilder is re-exported from operator/pkg/builder for use within this package.
type WorkflowBuilder = builder.WorkflowBuilder

// DefaultWorkflowBuilder is re-exported from operator/pkg/builder for use within this package.
type DefaultWorkflowBuilder = builder.DefaultWorkflowBuilder

// defaultCommand and defaultName expose builder constants for intra-package tests.
var defaultCommand = builder.DefaultCommand

const defaultName = builder.DefaultName
