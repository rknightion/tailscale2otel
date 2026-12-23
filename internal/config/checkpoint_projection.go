package config

import (
	"fmt"
	"strings"

	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/objectstore"
)

// validateKubernetesCheckpointProjection rejects a configuration whose bounded
// object-store seen rows cannot fit the current Kubernetes checkpoint shard.
// The guard deliberately covers only checkpoint.store=kubernetes: file and
// memory stores do not have the ConfigMap data ceiling.
func (c *Config) validateKubernetesCheckpointProjection() error {
	if c.Checkpoint.Store != "kubernetes" {
		return nil
	}
	feeds := c.checkpointProjectionFeeds()
	if len(feeds) == 0 {
		return nil
	}
	projection, err := objectstore.ProjectCheckpointSize(
		feeds,
		collector.ShardKey,
		collector.KubernetesCheckpointDataLimit,
	)
	if err != nil {
		return fmt.Errorf("checkpoint.store=kubernetes: project object-store checkpoint size: %w", err)
	}
	for shard, details := range projection.Shards {
		if !details.OverLimit {
			continue
		}
		paths := strings.Join(details.MaxSeenKeysPaths, ", ")
		if paths == "" {
			paths = "the enabled object-store max_seen_keys settings"
		}
		return fmt.Errorf(
			"checkpoint.store=kubernetes projected checkpoint shard %q is %d bytes > %d-byte ConfigMap data limit: lower one or more of %s",
			shard,
			details.Bytes,
			projection.Limit,
			paths,
		)
	}
	return nil
}

// checkpointProjectionFeeds resolves the same object-store destinations that
// app registers and supplies their operator-facing max_seen_keys paths for a
// useful startup error. It intentionally projects only the bounded seen rows;
// cursor, scan and gap state have no configuration-only cardinality bound and
// remain protected by the store's visible no-truncation oversize error.
func (c *Config) checkpointProjectionFeeds() []objectstore.CheckpointProjectionFeed {
	signals := [...]struct {
		enabled bool
		spec    objectStoreSignalSpec
		resolve func(string) (ObjectStoreConfig, bool)
	}{
		{c.Collectors.Flowlogs.Enabled && objectStoreSource(c.Collectors.Flowlogs.Source), objectStoreFlowSpec, c.FlowObjectStore},
		{c.Collectors.Auditlogs.Enabled && objectStoreSource(c.Collectors.Auditlogs.Source), objectStoreAuditSpec, c.AuditObjectStore},
		{c.Collectors.K8sAudit.Enabled, objectStoreK8sAuditSpec, c.K8sAuditObjectStore},
	}

	var feeds []objectstore.CheckpointProjectionFeed
	addTailnet := func(tailnet, entryPrefix string) {
		for _, signal := range signals {
			if !signal.enabled {
				continue
			}
			dest, ok := signal.resolve(tailnet)
			if !ok {
				continue
			}
			path := signal.spec.globalKey
			if entryPrefix != "" {
				path = entryPrefix + signal.spec.entryKey
			}
			feeds = append(feeds, objectstore.CheckpointProjectionFeed{
				Tailnet:         tailnet,
				Provider:        "s3",
				Signal:          signal.spec.signal,
				Endpoint:        dest.Endpoint,
				Bucket:          dest.Bucket,
				Prefix:          dest.Prefix,
				MaxSeenKeys:     dest.MaxSeenKeys,
				MaxSeenKeysPath: path + ".max_seen_keys",
			})
		}
	}

	if len(c.Tailnets) == 0 {
		addTailnet(c.Tailscale.Tailnet, "")
	} else {
		for i, tailnet := range c.Tailnets {
			addTailnet(tailnet.Name, fmt.Sprintf("tailnets[%d].", i))
		}
	}
	return feeds
}
