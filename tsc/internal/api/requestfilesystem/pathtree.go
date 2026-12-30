package requestfilesystem

import (
	"io/fs"
	"maps"
	"slices"
	"time"

	"github.com/microsoft/TypeScript/tsc/internal/tspath"
	"github.com/microsoft/TypeScript/tsc/internal/vfs"
)

type requestFallback uint8

const (
	requestFallbackInherit requestFallback = iota
	requestFallbackAllowed
	requestFallbackMissing
)

type requestEntry interface {
	isRequestEntry()
}

type requestFile struct {
	fileName tspath.RootedFilePath
	content  string
}

type requestSymlink struct {
	linkName tspath.RootedPath
	target   tspath.RootedPath
	host     bool
}

type requestDirectory struct {
	directoryName tspath.RootedDirectoryPath
	listing       *vfs.Entries
}

func (*requestFile) isRequestEntry()      {}
func (*requestSymlink) isRequestEntry()   {}
func (*requestDirectory) isRequestEntry() {}

func (file *requestFile) Name() string               { return file.fileName.BaseName() }
func (file *requestFile) Size() int64                { return int64(len(file.content)) }
func (file *requestFile) Mode() fs.FileMode          { return 0o444 }
func (file *requestFile) ModTime() time.Time         { return time.Time{} }
func (file *requestFile) IsDir() bool                { return false }
func (file *requestFile) Sys() any                   { return nil }
func (file *requestFile) Type() fs.FileMode          { return file.Mode().Type() }
func (file *requestFile) Info() (fs.FileInfo, error) { return file, nil }

func (directory *requestDirectory) Name() string {
	return directory.directoryName.BaseName()
}
func (directory *requestDirectory) Size() int64                { return 0 }
func (directory *requestDirectory) Mode() fs.FileMode          { return fs.ModeDir | 0o555 }
func (directory *requestDirectory) ModTime() time.Time         { return time.Time{} }
func (directory *requestDirectory) IsDir() bool                { return true }
func (directory *requestDirectory) Sys() any                   { return nil }
func (directory *requestDirectory) Type() fs.FileMode          { return directory.Mode().Type() }
func (directory *requestDirectory) Info() (fs.FileInfo, error) { return directory, nil }

var (
	_ vfs.FileInfo = (*requestFile)(nil)
	_ vfs.DirEntry = (*requestFile)(nil)
	_ vfs.FileInfo = (*requestDirectory)(nil)
	_ vfs.DirEntry = (*requestDirectory)(nil)
)

type requestPathNode struct {
	entry        requestEntry
	fallback     requestFallback
	fallbackPath tspath.RootedPath
	children     map[tspath.PathKey]*requestPathNode
	hasSymlinks  bool
}

func (node *requestPathNode) replacesSubtree() bool {
	switch node.entry.(type) {
	case *requestFile, *requestSymlink:
		return true
	}
	return false
}

// requestPathAncestors returns path and its ancestors, from the root down, appended to paths.
func requestPathAncestors(path tspath.PathKey, paths []tspath.PathKey) []tspath.PathKey {
	for {
		paths = append(paths, path)
		parent := path.Parent()
		if parent == path {
			break
		}
		path = parent
	}
	slices.Reverse(paths)
	return paths
}

func (node *requestPathNode) ensure(path tspath.PathKey) *requestPathNode {
	for _, ancestor := range requestPathAncestors(path, nil) {
		if node.children == nil {
			node.children = make(map[tspath.PathKey]*requestPathNode)
		}
		child := node.children[ancestor]
		if child == nil {
			child = &requestPathNode{}
			node.children[ancestor] = child
		}
		node = child
	}
	return node
}

// requestPathWalkResult is everything the tree knows about a path.
type requestPathWalkResult struct {
	// The node of the path itself, or nil.
	node     *requestPathNode
	fallback requestFallback
	// Whether a proper ancestor of the path is a file.
	hasFileAncestor bool
	// The symlink closest to the root among the path and its ancestors, or nil.
	symlink     *requestSymlink
	symlinkPath tspath.PathKey
}

func (r requestPathWalkResult) info() vfs.FileInfo {
	if r.node == nil {
		return nil
	}
	info, _ := r.node.entry.(vfs.FileInfo)
	return info
}

func (node *requestPathNode) lookup(path tspath.PathKey) (*requestPathNode, requestFallback) {
	result := node.walk(path)
	return result.node, result.fallback
}

func (node *requestPathNode) walk(path tspath.PathKey) requestPathWalkResult {
	result := requestPathWalkResult{fallback: requestFallbackInherit}
	if node == nil {
		return result
	}
	if node.fallback != requestFallbackInherit {
		result.fallback = node.fallback
	}
	// Deep enough for nearly every path, and doesn't escape.
	var buffer [24]tspath.PathKey
	for _, ancestor := range requestPathAncestors(path, buffer[:0]) {
		node = node.children[ancestor]
		if node == nil {
			break
		}
		if node.fallback != requestFallbackInherit {
			result.fallback = node.fallback
		}
		switch entry := node.entry.(type) {
		case *requestFile:
			if ancestor != path {
				result.hasFileAncestor = true
			}
		case *requestSymlink:
			if result.symlink == nil {
				result.symlink = entry
				result.symlinkPath = ancestor
			}
		}
	}
	result.node = node
	return result
}

func (node *requestPathNode) walkSymlinks(visit func(tspath.PathKey, *requestSymlink)) {
	if node == nil || !node.hasSymlinks {
		return
	}
	for path, child := range node.children {
		if symlink, ok := child.entry.(*requestSymlink); ok {
			visit(path, symlink)
		}
		child.walkSymlinks(visit)
	}
}

func (node *requestPathNode) entries() (vfs.Entries, bool) {
	if node == nil {
		return vfs.Entries{}, false
	}
	directory, ok := node.entry.(*requestDirectory)
	if !ok {
		return vfs.Entries{}, false
	}
	if directory.listing != nil {
		return cloneEntries(*directory.listing), true
	}
	var entries vfs.Entries
	for _, child := range node.children {
		switch entry := child.entry.(type) {
		case *requestFile:
			entries.Files = append(entries.Files, entry.fileName.BaseName())
		case *requestDirectory:
			entries.Directories = append(entries.Directories, entry.directoryName.BaseName())
		}
	}
	slices.Sort(entries.Files)
	slices.Sort(entries.Directories)
	return entries, true
}

func composeRequestPaths(base *requestPathNode, overlay *requestPathNode, fallback requestFallback, caseSensitivity tspath.CaseSensitivity) *requestPathNode {
	if overlay == nil {
		return base
	}
	if overlay.fallback != requestFallbackInherit {
		fallback = overlay.fallback
		base = nil
	}
	if overlay.replacesSubtree() {
		base = nil
	}
	var result requestPathNode
	if base != nil {
		result = *base
	}
	result.children = maps.Clone(result.children)
	if overlay.fallback != requestFallbackInherit || overlay.replacesSubtree() {
		result.fallback = fallback
		result.fallbackPath = overlay.fallbackPath
	}
	previousDirectory, _ := result.entry.(*requestDirectory)
	overlayDirectory, _ := overlay.entry.(*requestDirectory)
	if overlay.entry != nil {
		result.entry = overlay.entry
		if overlayDirectory != nil && overlayDirectory.listing == nil && previousDirectory != nil {
			result.entry = &requestDirectory{directoryName: overlayDirectory.directoryName, listing: previousDirectory.listing}
		}
	}
	for path, child := range overlay.children {
		if result.children == nil {
			result.children = make(map[tspath.PathKey]*requestPathNode)
		}
		result.children[path] = composeRequestPaths(result.children[path], child, fallback, caseSensitivity)
	}
	if directory, ok := result.entry.(*requestDirectory); ok && directory.listing != nil && (overlayDirectory == nil || overlayDirectory.listing == nil) {
		entries := cloneEntries(*directory.listing)
		equal := func(left string, right string) bool {
			return caseSensitivity.GetComparer()(left, right) == 0
		}
		for path, child := range overlay.children {
			name := path.BaseName()
			if child.fallback == requestFallbackMissing || child.replacesSubtree() {
				entries.Files = slices.DeleteFunc(entries.Files, func(entry string) bool { return equal(entry, name) })
				entries.Directories = slices.DeleteFunc(entries.Directories, func(entry string) bool { return equal(entry, name) })
				for entry := range entries.Symlinks {
					if equal(entry, name) {
						delete(entries.Symlinks, entry)
					}
				}
			}
			switch entry := child.entry.(type) {
			case *requestFile:
				entries = mergeEntries(entries, vfs.Entries{Files: []string{entry.fileName.BaseName()}}, equal)
			case *requestDirectory:
				entries = mergeEntries(entries, vfs.Entries{Directories: []string{entry.directoryName.BaseName()}}, equal)
			}
		}
		result.entry = &requestDirectory{directoryName: directory.directoryName, listing: &entries}
	}
	_, result.hasSymlinks = result.entry.(*requestSymlink)
	for _, child := range result.children {
		result.hasSymlinks = result.hasSymlinks || child.hasSymlinks
	}
	return &result
}

func requestPathContains(parent tspath.PathKey, path tspath.PathKey) bool {
	return parent.ContainsPath(path)
}
