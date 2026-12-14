package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/state"
	"github.com/wasilak/nim/pkg/style"
)

// StateMvOptions contains options for the StateMv operation.
type StateMvOptions struct {
	Source      string
	Destination string
}

// StateMvResult contains the result of a state move operation.
type StateMvResult struct {
	SrcKind  string
	SrcGroup string
	SrcItem  string
	DstKind  string
	DstGroup string
	DstItem  string
	// Moved is the number of items moved when a whole group moved (SrcItem is empty).
	Moved   int
	Success bool
}

// Parsing of resource references is performed by resource.ParseResourceID

// StateMv moves an item, or a whole group when the source has no [Item], to
// another resource group in state only. Source and destination may be module
// addresses (module.cli.Kind/group). The source must exist in state, and the
// destination group must exist in desired config.
func (e *Engine) StateMv(ctx context.Context, opts StateMvOptions) (*StateMvResult, error) {
	// Parse source
	srcRID, err := resource.ParseResourceID(opts.Source)
	if err != nil {
		return nil, fmt.Errorf("invalid source: %w", err)
	}
	srcKind, srcGroup, srcItem := srcRID.Kind, srcRID.Group, srcRID.Item

	// Parse destination
	dstRID, err := resource.ParseResourceID(opts.Destination)
	if err != nil {
		return nil, fmt.Errorf("invalid destination: %w", err)
	}
	dstKind, dstGroup, dstItem := dstRID.Kind, dstRID.Group, dstRID.Item

	// Load current state
	state, err := e.StateBackend.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load state: %w", err)
	}

	// Load desired resources to validate destination group exists
	resources, err := e.loadResources(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load desired resources: %w", err)
	}

	if srcItem == "" {
		return e.stateMvGroup(ctx, state, resources, srcRID, dstRID)
	}

	// Validate source item exists in state
	srcRes, exists := state.GetResourceGroup(srcKind, srcGroup)
	if !exists {
		return nil, fmt.Errorf("source group %s/%s not found in state", srcKind, srcGroup)
	}

	// Validate source item exists with better error message
	found := false
	var availableItems []string
	for _, item := range srcRes.Items {
		availableItems = append(availableItems, item.Name)
		if item.Name == srcItem {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("source item %q not found in group %s/%s\n\nAvailable items:\n  %s",
			srcItem, srcKind, srcGroup, strings.Join(availableItems, "\n  "))
	}

	// If destination item name not provided, use source item name
	if dstItem == "" {
		dstItem = srcItem
	}

	// Validate source and destination kinds match
	if srcKind != dstKind {
		return nil, fmt.Errorf("cannot move between different kinds: %s → %s", srcKind, dstKind)
	}

	// Validate destination group exists in desired config
	if err := requireDesiredGroup(resources, dstKind, dstGroup); err != nil {
		return nil, err
	}

	// Validate destination group actually contains the item in desired config
	dstGroupHasItem := false
	var availableItemsInDst []string
	for _, res := range resources {
		if res.GetKind() == dstKind && res.GetMetadata().Name == dstGroup {
			group := res.ToGroup()
			for _, item := range group.Items {
				availableItemsInDst = append(availableItemsInDst, item.Name)
				if item.Name == dstItem {
					dstGroupHasItem = true
					break
				}
			}
			break
		}
	}
	if !dstGroupHasItem {
		return nil, fmt.Errorf("destination group %s/%s does not contain item %q in desired configuration\n\nAvailable items in %s/%s:\n  %s",
			dstKind, dstGroup, dstItem, dstKind, dstGroup, strings.Join(availableItemsInDst, "\n  "))
	}

	// Validate destination doesn't already have the item
	dstRes, exists := state.GetResourceGroup(dstKind, dstGroup)
	if exists {
		for _, item := range dstRes.Items {
			if item.Name == dstItem {
				return nil, fmt.Errorf("destination group %s/%s already contains item %s", dstKind, dstGroup, dstItem)
			}
		}
	}

	// Perform the move
	_, success := state.MoveItem(srcKind, srcGroup, srcItem, dstKind, dstGroup, dstItem)
	if !success {
		return nil, fmt.Errorf("failed to move item (internal error)")
	}

	// Save state
	if err := e.StateBackend.Save(ctx, state); err != nil {
		return nil, fmt.Errorf("failed to save state: %w", err)
	}

	return &StateMvResult{
		SrcKind:  srcKind,
		SrcGroup: srcGroup,
		SrcItem:  srcItem,
		DstKind:  dstKind,
		DstGroup: dstGroup,
		DstItem:  dstItem,
		Success:  true,
	}, nil
}

// requireDesiredGroup fails when no manifest declares the group.
func requireDesiredGroup(resources []resource.Resource, kind, group string) error {
	var available []string
	for _, res := range resources {
		if res.GetKind() != kind {
			continue
		}
		name := res.GetMetadata().Name
		if name == group {
			return nil
		}
		available = append(available, resource.FormatAddress(kind, name, ""))
	}
	return fmt.Errorf("destination group %s does not exist in desired configuration\n\nAvailable groups in %s:\n  %s",
		resource.FormatAddress(kind, group, ""), kind, strings.Join(available, "\n  "))
}

// stateMvGroup moves all items of the source group into the destination group.
func (e *Engine) stateMvGroup(ctx context.Context, st *state.State, resources []resource.Resource, src, dst resource.ResourceID) (*StateMvResult, error) {
	if dst.Item != "" {
		return nil, fmt.Errorf("destination %q has an item; a group move needs a group as destination", resource.FormatAddress(dst.Kind, dst.Group, dst.Item))
	}
	if dst.Group == "" {
		return nil, fmt.Errorf("destination must name a group: Kind/Group or module.<name>.Kind/Group")
	}
	if src.Kind != dst.Kind {
		return nil, fmt.Errorf("cannot move between different kinds: %s → %s", src.Kind, dst.Kind)
	}
	if err := requireDesiredGroup(resources, dst.Kind, dst.Group); err != nil {
		return nil, err
	}
	n, err := st.MoveGroup(src.Kind, src.Group, dst.Group)
	if err != nil {
		return nil, err
	}
	if err := e.StateBackend.Save(ctx, st); err != nil {
		return nil, fmt.Errorf("failed to save state: %w", err)
	}
	return &StateMvResult{SrcKind: src.Kind, SrcGroup: src.Group, DstKind: dst.Kind, DstGroup: dst.Group, Moved: n, Success: true}, nil
}

// DisplayStateMvResult displays the result of a state move operation.
func DisplayStateMvResult(result *StateMvResult) {
	fmt.Println()
	if result.SrcItem == "" {
		fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "Successfully moved %d item(s)", result.Moved))
	} else {
		fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "Successfully moved %s", result.DstItem))
	}
	fmt.Printf("  From: %s\n", style.DimStyle.Render(resource.FormatAddress(result.SrcKind, result.SrcGroup, "")))
	fmt.Printf("  To:   %s\n", style.DimStyle.Render(resource.FormatAddress(result.DstKind, result.DstGroup, "")))
	fmt.Println()
}
