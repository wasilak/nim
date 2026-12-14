package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/targetindex"
)

// loadTargetIndex returns the target index. explicitNS is the
// --namespace/NIM_NAMESPACE value ("" lets profiles decide). A warm cache
// needs only stat calls; a cold cache loads config, facts, state and
// manifests (no provider runs, no network except an S3 state backend).
func loadTargetIndex(ctx context.Context, explicitNS string) (*targetindex.Index, error) {
	cfg, err := config.LoadConfigFromDefaultPath()
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	dir, err := targetindex.CacheDir()
	if err != nil {
		return nil, err
	}
	// Without an explicit namespace the profile decides; it depends on facts,
	// NIM_PROFILE and profiles.yaml (part of the key).
	keyNS := explicitNS
	if keyNS == "" {
		keyNS = "auto:" + os.Getenv("NIM_PROFILE")
	}
	key, err := targetindex.ComputeKey(cfg.DotfilesRoot, keyNS, Version)
	if err != nil {
		return nil, err
	}
	idx, err := targetindex.Load(dir, key)
	if err != nil {
		return nil, err
	}
	if idx == nil {
		eng, err := engine.NewEngine(ctx)
		if err != nil {
			return nil, fmt.Errorf("initializing engine: %w", err)
		}
		eng.TemplateContext.Namespace = eng.TemplateNamespace(explicitNS)
		resources, err := eng.LoadActiveResources(ctx, eng.ActiveNamespace(explicitNS))
		if err != nil {
			return nil, fmt.Errorf("loading resources: %w", err)
		}
		st, err := eng.StateBackend.Load(ctx)
		if err != nil {
			return nil, fmt.Errorf("loading state: %w", err)
		}
		idx = targetindex.Build(resources, st.Resources)
		idx.Key = key
		if err := targetindex.Save(dir, idx); err != nil {
			slog.Debug("saving target cache failed", "err", err)
		}
	}
	snap, err := targetindex.LoadStatus(dir)
	if err != nil {
		return nil, err
	}
	idx.ApplyStatus(snap)
	return idx, nil
}

// recordStatus merges updates into the status snapshot. Failures only log:
// the snapshot is a convenience for completion and must never fail a run.
func recordStatus(updates map[string]targetindex.Status) {
	dir, err := targetindex.CacheDir()
	if err == nil {
		err = targetindex.SaveStatus(dir, updates)
	}
	if err != nil {
		slog.Debug("saving status snapshot failed", "err", err)
	}
}

// recordPlanStatus stores statuses derived from a plan.
func recordPlanStatus(plans map[string]provider.GroupPlan) {
	recordStatus(targetindex.StatusFromPlans(plans))
}
