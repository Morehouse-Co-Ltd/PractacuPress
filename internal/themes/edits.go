package themes

import (
	"encoding/json"
	"fmt"
	"strings"

	xhtml "golang.org/x/net/html"
)

// Editable ops the page builder can persist. The renderer applies the same set;
// anything unrecognised is ignored so a stale op never breaks a page.
const (
	OpSetText  = "set_text"
	OpSetAttr  = "set_attr"
	OpSetImage = "set_image"
	OpHide     = "hide"
	OpMove     = "move"
	OpInsert   = "insert_component"

	MaxEditOps    = 300
	MaxEditValue  = 4000
	MaxEditAttr   = 2000
	MaxEditTarget = 200
	MaxEditThemes = 40
	MaxEditPages  = 100
)

// EditOp is one saved page override.
type EditOp struct {
	Op        string `json:"op"`
	Target    string `json:"target,omitempty"`
	Attr      string `json:"attr,omitempty"`
	Value     string `json:"value,omitempty"`
	Alt       string `json:"alt,omitempty"`
	Hidden    *bool  `json:"hidden,omitempty"`
	Before    string `json:"before,omitempty"`
	After     string `json:"after,omitempty"`
	Component string `json:"component,omitempty"`
	Zone      string `json:"zone,omitempty"`
	Index     *int   `json:"index,omitempty"`
}

// PageEdits is one page's override document.
type PageEdits struct {
	Version int      `json:"version"`
	Ops     []EditOp `json:"ops"`
}

// EditsFor returns the operations saved for one theme page. A malformed subtree
// yields no operations: the theme page still renders from its own markup.
func EditsFor(raw json.RawMessage, pageKey string) []EditOp {
	if len(raw) == 0 || pageKey == "" {
		return nil
	}
	var pages map[string]json.RawMessage
	if err := json.Unmarshal(raw, &pages); err != nil {
		return nil
	}
	document, ok := pages[pageKey]
	if !ok {
		return nil
	}
	var parsed PageEdits
	if err := json.Unmarshal(document, &parsed); err != nil {
		return nil
	}
	if len(parsed.Ops) > MaxEditOps {
		parsed.Ops = parsed.Ops[:MaxEditOps]
	}
	return parsed.Ops
}

// editAttributes are the only attributes an operation may set.
var editAttributes = map[string]bool{
	"href": true, "src": true, "alt": true, "title": true,
	"poster": true, "class": true, "role": true, "aria-label": true,
}

// targetRef is one addressable element of the page source.
type targetRef struct {
	node      *xhtml.Node
	target    string
	component string
	field     string
	index     int
}

// collectTargets indexes the elements the page builder can address. Host zones
// (data-pp-zone) are skipped: they are filled by the server and must not be
// editable.
func collectTargets(root *xhtml.Node) (map[string]*targetRef, []*targetRef) {
	byTarget := make(map[string]*targetRef)
	ordered := make([]*targetRef, 0, 64)
	index := 0
	var walk func(node *xhtml.Node, component string)
	walk = func(node *xhtml.Node, component string) {
		if node.Type == xhtml.ElementNode && nodeAttribute(node, "data-pp-zone") != "" {
			return
		}
		if node.Type == xhtml.ElementNode {
			index++
			pathTarget := fmt.Sprintf("path:%d", index)
			target := pathTarget
			if id := strings.TrimSpace(nodeAttribute(node, "data-pp-id")); isValidTargetID(id) {
				target = "id:" + id
			}
			nextComponent := component
			if name := strings.TrimSpace(nodeAttribute(node, "data-pp-component")); name != "" {
				nextComponent = target
			}
			ref := &targetRef{
				node:      node,
				target:    target,
				component: nextComponent,
				field:     strings.TrimSpace(nodeAttribute(node, "data-pp-field")),
				index:     index,
			}
			if nodeAttribute(node, "data-pp-component") != "" {
				ref.component = target
			}
			if _, duplicate := byTarget[pathTarget]; !duplicate {
				byTarget[pathTarget] = ref
			}
			if target != pathTarget {
				if _, duplicate := byTarget[target]; !duplicate {
					byTarget[target] = ref
				}
			}
			ordered = append(ordered, ref)
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child, nextComponent)
			}
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child, component)
		}
	}
	walk(root, "")
	return byTarget, ordered
}

// isEditableNode reports whether an element carries an explicit edit marker.
func isEditableNode(node *xhtml.Node) bool {
	if node.Type != xhtml.ElementNode {
		return false
	}
	if strings.TrimSpace(nodeAttribute(node, "data-pp-field")) != "" {
		return true
	}
	if _, ok := attribute(node, "data-pp-editable"); ok {
		return true
	}
	return false
}

func isValidTargetID(value string) bool {
	if value == "" || len(value) > 100 {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == ':' {
			continue
		}
		return false
	}
	return true
}

// ApplyEdits mutates the parsed document. Invalid ops are skipped; the renderer
// must never fail because an override refers to markup the theme no longer has.
func ApplyEdits(document *xhtml.Node, ops []EditOp, loader ComponentLoader) {
	if len(ops) == 0 {
		return
	}
	byTarget, _ := collectTargets(document)
	for _, op := range ops {
		target := strings.TrimSpace(op.Target)
		ref := byTarget[target]
		switch op.Op {
		case OpSetText:
			if ref == nil || ref.node == nil || len([]rune(op.Value)) > MaxEditValue {
				continue
			}
			replaceWithText(ref.node, op.Value)
		case OpSetAttr:
			if ref == nil || ref.node == nil {
				continue
			}
			attr := strings.ToLower(strings.TrimSpace(op.Attr))
			if !editAttributes[attr] || len([]rune(op.Value)) > MaxEditAttr {
				continue
			}
			if (attr == "href" || attr == "src" || attr == "poster") && SafeHref(op.Value) == "" && strings.TrimSpace(op.Value) != "" {
				continue
			}
			if strings.TrimSpace(op.Value) == "" {
				removeAttribute(ref.node, attr)
				continue
			}
			setAttribute(ref.node, attr, op.Value)
		case OpSetImage:
			if ref == nil || ref.node == nil || SafeHref(op.Value) == "" {
				continue
			}
			setAttribute(ref.node, "src", op.Value)
			if op.Alt != "" {
				setAttribute(ref.node, "alt", op.Alt)
			}
		case OpHide:
			if ref == nil || ref.node == nil {
				continue
			}
			hidden := true
			if op.Hidden != nil {
				hidden = *op.Hidden
			}
			if hidden {
				setAttribute(ref.node, "hidden", "")
			} else {
				removeAttribute(ref.node, "hidden")
			}
		case OpMove:
			if ref == nil || ref.node == nil {
				continue
			}
			anchor := byTarget[strings.TrimSpace(op.Before)]
			before := true
			if anchor == nil {
				anchor = byTarget[strings.TrimSpace(op.After)]
				before = false
			}
			if anchor == nil || anchor.node == nil || anchor.node == ref.node || isAncestor(ref.node, anchor.node) {
				continue
			}
			detach(ref.node)
			if before {
				anchor.node.Parent.InsertBefore(ref.node, anchor.node)
			} else {
				anchor.node.Parent.InsertBefore(ref.node, anchor.node.NextSibling)
			}
		case OpInsert:
			insertComponent(document, op, loader)
		}
	}
}

// insertComponent appends a component partial to a page zone.
func insertComponent(document *xhtml.Node, op EditOp, loader ComponentLoader) {
	component := strings.TrimSpace(op.Component)
	if component == "" || loader == nil {
		return
	}
	partial, ok := loader(component)
	if !ok {
		return
	}
	fragment, err := RenderFragment(partial)
	if err != nil {
		return
	}
	zone := strings.TrimSpace(op.Zone)
	var container *xhtml.Node
	if zone != "" {
		container = findZone(document, zone)
	}
	if container == nil {
		container = findElement(document, "main")
	}
	if container == nil {
		container = findElement(document, "body")
	}
	if container == nil {
		return
	}
	index := -1
	if op.Index != nil {
		index = *op.Index
	}
	for _, child := range fragment {
		if index >= 0 && index <= len(childNodes(container)) {
			anchor := nodeAt(container, index)
			container.InsertBefore(child, anchor)
			index++
			continue
		}
		appendNode(container, child)
	}
}

func childNodes(n *xhtml.Node) []*xhtml.Node {
	nodes := make([]*xhtml.Node, 0, 8)
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		nodes = append(nodes, child)
	}
	return nodes
}

func nodeAt(parent *xhtml.Node, index int) *xhtml.Node {
	current := 0
	for child := parent.FirstChild; child != nil; child = child.NextSibling {
		if current == index {
			return child
		}
		current++
	}
	return nil
}

func isAncestor(ancestor, node *xhtml.Node) bool {
	for current := node.Parent; current != nil; current = current.Parent {
		if current == ancestor {
			return true
		}
	}
	return false
}

func attribute(node *xhtml.Node, name string) (string, bool) {
	for _, attr := range node.Attr {
		if attr.Key == name {
			return attr.Val, true
		}
	}
	return "", false
}

// ComponentLoader returns the partial HTML of one declared component.
type ComponentLoader func(id string) (string, bool)
