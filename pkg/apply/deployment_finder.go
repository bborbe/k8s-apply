// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package apply

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bborbe/errors"
	"github.com/golang/glog"
	"go.yaml.in/yaml/v3"
)

//counterfeiter:generate -o ../../mocks/deployment-finder.go --fake-name DeploymentFinder . DeploymentFinder

// DeploymentRef identifies one Deployment by namespace and name.
type DeploymentRef struct {
	Namespace string
	Name      string
}

// String renders the reference as the contiguous token <namespace>/<name>.
func (r DeploymentRef) String() string {
	return r.Namespace + "/" + r.Name
}

// DeploymentFinder names the Deployments a component's manifests declare.
type DeploymentFinder interface {
	Find(ctx context.Context, component *Component) ([]DeploymentRef, error)
}

// NewDeploymentFinder returns a DeploymentFinder that reads the component's own
// top-level *.yaml files. It reads the manifests as written, before make renders
// them: a literal metadata.namespace is used, while an absent or templated
// namespace falls back to defaultNamespace. metadata.name must be a literal; a
// name that is itself a template cannot be resolved here, so it is refused
// rather than guessed.
func NewDeploymentFinder(defaultNamespace string) DeploymentFinder {
	return &deploymentFinder{defaultNamespace: defaultNamespace}
}

type deploymentFinder struct {
	defaultNamespace string
}

type manifestHeader struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	} `yaml:"metadata"`
}

func (d *deploymentFinder) Find(
	ctx context.Context,
	component *Component,
) ([]DeploymentRef, error) {
	if d.defaultNamespace == "" {
		return nil, errors.Errorf(
			ctx,
			"default namespace is empty: cannot resolve Deployment namespaces",
		)
	}
	paths, err := filepath.Glob(filepath.Join(component.Dir, "*.yaml"))
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "list manifests of '%s' failed", component.Path)
	}
	sort.Strings(paths)
	var refs []DeploymentRef
	for _, path := range paths {
		found, err := deploymentRefs(ctx, path, d.defaultNamespace)
		if err != nil {
			return nil, errors.Wrapf(ctx, err, "find deployments of '%s' failed", component.Path)
		}
		refs = append(refs, found...)
	}
	return refs, nil
}

func deploymentRefs(
	ctx context.Context,
	path string,
	defaultNamespace string,
) ([]DeploymentRef, error) {
	// #nosec G304 -- path comes from a glob inside the resolver-validated component dir.
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "read manifest '%s' failed", path)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var refs []DeploymentRef
	for {
		var header manifestHeader
		err := decoder.Decode(&header)
		if err == io.EOF {
			return refs, nil
		}
		if err != nil {
			// A manifest the yaml parser cannot read (an unquoted template, say)
			// is not this check's to reject: make renders it, and refusing here
			// would block applies that work today.
			glog.V(1).Infof("skip manifest %s for deployment discovery: %v", path, err)
			return refs, nil
		}
		if header.Kind != "Deployment" {
			continue
		}
		if header.Metadata.Name == "" || strings.Contains(header.Metadata.Name, "{{") {
			return nil, errors.Errorf(
				ctx,
				"manifest '%s' declares a Deployment whose name '%s' is not a literal: cannot capture its pre-apply image",
				path,
				header.Metadata.Name,
			)
		}
		namespace := header.Metadata.Namespace
		if namespace == "" || strings.Contains(namespace, "{{") {
			namespace = defaultNamespace
		}
		refs = append(refs, DeploymentRef{Namespace: namespace, Name: header.Metadata.Name})
	}
}
