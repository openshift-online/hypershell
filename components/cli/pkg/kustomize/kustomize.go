// Package kustomize is the single shared kustomize rendering implementation for
// the HyperShell stack. It renders a Kustomize root in process through an
// in-memory-capable filesystem, with no shell-out to an external `kustomize`
// binary.
//
// It has exactly two callers: the `hsctl apply -k` command (which renders a
// directory on disk) and the control plane's RepositoryReconciler (which renders
// a subtree fetched over the GitHub API into an in-memory filesystem). Keeping
// one implementation means the CLI and the server render identically and there
// is no second, divergent renderer to drift. See
// specs/platform/openshell-gateway.spec.md ("Shared Kustomize Library").
package kustomize

import (
	"fmt"

	"sigs.k8s.io/kustomize/api/konfig"
	"sigs.k8s.io/kustomize/api/krusty"
	"sigs.k8s.io/kustomize/api/resmap"
	"sigs.k8s.io/kustomize/api/types"
	"sigs.k8s.io/kustomize/kyaml/filesys"
	"sigs.k8s.io/kustomize/kyaml/yaml"
)

// OriginAnnotationKey is the annotation that kustomize sets on each rendered
// object when the origin annotations are enabled (WithOriginAnnotations). Its
// value is a YAML document with the `path` of the file that declared the object,
// relative to the kustomize root, and the `repo` of a remote base.
const OriginAnnotationKey = "config.kubernetes.io/origin"

// Option changes one Build. With no option, Build renders exactly as the
// kustomize defaults do.
type Option func(*buildOptions)

type buildOptions struct {
	originAnnotations bool
}

// WithOriginAnnotations enables the kustomize origin annotations (the
// kustomization `buildMetadata: [originAnnotations]` option) for the render, so
// that each rendered object carries OriginAnnotationKey. It is off by default, so
// `hsctl apply -k` renders as before. kustomize offers the option only in the root
// kustomization file, so Build adds it to the content that kustomize reads from
// that file through a read-only view of fSys: no file of fSys changes. The caller
// removes the annotation before it uses an object (data-model.spec.md,
// PLAT-DATA-11, "Source path").
func WithOriginAnnotations() Option {
	return func(o *buildOptions) { o.originAnnotations = true }
}

// Build renders the Kustomize root at path within fSys and returns the parsed
// resources as a resmap.ResMap. The caller supplies the filesystem: an on-disk
// filesystem (filesys.MakeFsOnDisk) for a local directory, or an in-memory
// filesystem (filesys.MakeFsInMemory) populated from a fetched subtree.
//
// Rendering uses kustomize's default options, which disable all plugins (no
// arbitrary generator/transformer execution) and restrict local file loading to
// the kustomize root directory. Note that remote bases referenced via git or
// http URLs in kustomization.yaml are not blocked by the root-only load
// restriction.
func Build(fSys filesys.FileSystem, path string, opts ...Option) (resmap.ResMap, error) {
	if fSys == nil {
		return nil, fmt.Errorf("kustomize build failed: nil filesystem")
	}
	var o buildOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	if o.originAnnotations {
		view, err := newOriginView(fSys, path)
		if err != nil {
			return nil, fmt.Errorf("kustomize build failed: %w", err)
		}
		fSys = view
	}

	// MakeDefaultOptions already sets LoadRestrictionsRootOnly and a disabled
	// plugin config; it is the security posture the shared library guarantees for
	// both callers. Keep it explicit here so a future options change is a
	// deliberate edit in one place.
	k := krusty.MakeKustomizer(krusty.MakeDefaultOptions())

	resMap, err := k.Run(fSys, path)
	if err != nil {
		return nil, fmt.Errorf("kustomize build failed: %w", err)
	}

	return resMap, nil
}

// BuildYAML renders the Kustomize root at path within fSys and returns the
// rendered resources as a single multi-document YAML stream. It is a convenience
// over Build for callers that prefer to parse the YAML with their own decoder.
func BuildYAML(fSys filesys.FileSystem, path string, opts ...Option) ([]byte, error) {
	resMap, err := Build(fSys, path, opts...)
	if err != nil {
		return nil, err
	}

	out, err := resMap.AsYaml()
	if err != nil {
		return nil, fmt.Errorf("kustomize build failed: serialize rendered resources: %w", err)
	}

	return out, nil
}

// originView is a view of a filesystem in which a read of the root kustomization
// file returns its content with `originAnnotations` in `buildMetadata`. Every other
// operation goes to the wrapped filesystem unchanged, and the view writes nothing,
// so the files that the caller read stay as they are.
type originView struct {
	filesys.FileSystem
	// roots holds the absolute path of each recognized kustomization file name in
	// the root directory.
	roots map[string]bool
}

func newOriginView(fSys filesys.FileSystem, root string) (*originView, error) {
	dir, _, err := fSys.CleanedAbs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve kustomize root %q: %w", root, err)
	}
	roots := make(map[string]bool, len(konfig.RecognizedKustomizationFileNames()))
	for _, name := range konfig.RecognizedKustomizationFileNames() {
		roots[dir.Join(name)] = true
	}
	return &originView{FileSystem: fSys, roots: roots}, nil
}

// ReadFile reads path from the wrapped filesystem and, for the root kustomization
// file, adds the origin annotations option to the content that it returns.
func (v *originView) ReadFile(path string) ([]byte, error) {
	data, err := v.FileSystem.ReadFile(path)
	if err != nil || !v.isRootKustomization(path) {
		return data, err
	}
	return withOriginAnnotations(data), nil
}

func (v *originView) isRootKustomization(path string) bool {
	if v.roots[path] {
		return true
	}
	dir, file, err := v.FileSystem.CleanedAbs(path)
	if err != nil || file == "" {
		return false
	}
	return v.roots[dir.Join(file)]
}

// withOriginAnnotations returns the kustomization content with
// `originAnnotations` added to its `buildMetadata` list. Content that is not a
// YAML mapping, or whose `buildMetadata` is not a list, is returned unchanged, so
// that kustomize reports the problem as it would without the option.
func withOriginAnnotations(data []byte) []byte {
	node, err := yaml.Parse(string(data))
	if err != nil || node == nil || node.YNode().Kind != yaml.MappingNode {
		return data
	}
	list, err := node.Pipe(yaml.LookupCreate(yaml.SequenceNode, "buildMetadata"))
	if err != nil || list == nil || list.YNode().Kind != yaml.SequenceNode {
		return data
	}
	for _, item := range list.Content() {
		if item.Kind == yaml.ScalarNode && item.Value == types.OriginAnnotations {
			return data
		}
	}
	list.YNode().Content = append(list.YNode().Content, &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   yaml.NodeTagString,
		Value: types.OriginAnnotations,
	})
	out, err := node.String()
	if err != nil {
		return data
	}
	return []byte(out)
}
