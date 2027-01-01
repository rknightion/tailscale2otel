package catalog_test

import (
	"slices"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/catalog"
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	tsemconv "github.com/rknightion/tailscale2otel/v6/internal/telemetry/semconv"
)

// TestWeaverSemconvMatchesCatalogAndAttrs pins that every Weaver-generated
// constant in internal/telemetry/semconv stays 100% faithful to the live
// telemetry catalog, internal/semconv attribute keys, and span names.
func TestWeaverSemconvMatchesCatalogAndAttrs(t *testing.T) {
	byName := make(map[string]metricdoc.Metric)
	for _, m := range catalog.Metrics() {
		byName[m.Name] = m
	}

	weaverMetrics := []struct {
		name, unit string
	}{
		{tsemconv.APIDurationName, tsemconv.APIDurationUnit},
		{tsemconv.APIRateLimitWaitName, tsemconv.APIRateLimitWaitUnit},
		{tsemconv.APIRequestsName, tsemconv.APIRequestsUnit},
		{tsemconv.APIRetriesName, tsemconv.APIRetriesUnit},
		{tsemconv.BuildInfoName, tsemconv.BuildInfoUnit},
		{tsemconv.CheckpointDiskSizeName, tsemconv.CheckpointDiskSizeUnit},
		{tsemconv.CheckpointPersistAgeName, tsemconv.CheckpointPersistAgeUnit},
		{tsemconv.CheckpointPersistErrorsName, tsemconv.CheckpointPersistErrorsUnit},
		{tsemconv.ComponentErrorsName, tsemconv.ComponentErrorsUnit},
		{tsemconv.ExportDatapointsName, tsemconv.ExportDatapointsUnit},
		{tsemconv.ExportDiagnosticsSuppressedName, tsemconv.ExportDiagnosticsSuppressedUnit},
		{tsemconv.ExportDurationName, tsemconv.ExportDurationUnit},
		{tsemconv.ExportFailuresName, tsemconv.ExportFailuresUnit},
		{tsemconv.ExportLogRecordsName, tsemconv.ExportLogRecordsUnit},
		{tsemconv.ExportSpansName, tsemconv.ExportSpansUnit},
		{tsemconv.IngressWalExpiredEntriesName, tsemconv.IngressWalExpiredEntriesUnit},
		{tsemconv.IngressWalPendingEntriesName, tsemconv.IngressWalPendingEntriesUnit},
		{tsemconv.IngressWalPendingSizeName, tsemconv.IngressWalPendingSizeUnit},
		{tsemconv.IngressWalPermanentDropsName, tsemconv.IngressWalPermanentDropsUnit},
		{tsemconv.LogCatchupSkippedName, tsemconv.LogCatchupSkippedUnit},
		{tsemconv.LogRecordTruncatedName, tsemconv.LogRecordTruncatedUnit},
		{tsemconv.LogTruncatedBytesName, tsemconv.LogTruncatedBytesUnit},
		{tsemconv.ProcessorDroppedName, tsemconv.ProcessorDroppedUnit},
		{tsemconv.ProcessorQueueCapacityName, tsemconv.ProcessorQueueCapacityUnit},
		{tsemconv.ProcessorQueueSizeName, tsemconv.ProcessorQueueSizeUnit},
		{tsemconv.ScrapeBudgetName, tsemconv.ScrapeBudgetUnit},
		{tsemconv.IoM7kniExporterCollectorDurationName, tsemconv.IoM7kniExporterCollectorDurationUnit},
		{tsemconv.IoM7kniExporterCollectorErrorsName, tsemconv.IoM7kniExporterCollectorErrorsUnit},
		{tsemconv.IoM7kniExporterCollectorLastSuccessTimestampName, tsemconv.IoM7kniExporterCollectorLastSuccessTimestampUnit},
		{tsemconv.ScrapeDurationName, tsemconv.ScrapeDurationUnit},
		{tsemconv.ScrapeLastTimestampName, tsemconv.ScrapeLastTimestampUnit},
		{tsemconv.ScrapeStalenessName, tsemconv.ScrapeStalenessUnit},
		{tsemconv.ScrapeSuccessName, tsemconv.ScrapeSuccessUnit},
		{tsemconv.SeriesActiveName, tsemconv.SeriesActiveUnit},
		{tsemconv.SeriesLimitName, tsemconv.SeriesLimitUnit},
		{tsemconv.SeriesOverflowingName, tsemconv.SeriesOverflowingUnit},
		{tsemconv.TailscalePeerLastProtocolCountName, tsemconv.TailscalePeerLastProtocolCountUnit},
		{tsemconv.UpName, tsemconv.UpUnit},
	}

	for _, wm := range weaverMetrics {
		got, ok := byName[wm.name]
		if !ok {
			t.Errorf("Weaver metric %q is not present in catalog.Metrics()", wm.name)
			continue
		}
		if got.Unit != wm.unit {
			t.Errorf("Weaver metric %q unit = %q, catalog unit = %q", wm.name, wm.unit, got.Unit)
		}
	}

	attrPairs := []struct {
		got, want string
	}{
		{string(tsemconv.ProviderKey), semconv.AttrProvider},
		{string(tsemconv.SpanClassKey), string(telemetry.SpanClassKey)},
		{string(tsemconv.ComponentKey), semconv.AttrComponent},
		{string(tsemconv.DedupSetKey), semconv.AttrDedupSet},
		{string(tsemconv.MetricGroupKey), semconv.AttrMetricGroup},
		{string(tsemconv.MetricNameKey), semconv.AttrMetricName},
		{string(tsemconv.OutcomeKey), semconv.AttrExportOutcome},
		{string(tsemconv.ReasonKey), semconv.AttrReason},
		{string(tsemconv.SignalKey), semconv.AttrExportSignal},
		{string(tsemconv.SourceKey), semconv.AttrIngestSource},
		{string(tsemconv.TailscaleAclEtagKey), semconv.AttrACLETag},
		{string(tsemconv.TailscaleAPIOperationKey), semconv.AttrAPIOperation},
		{string(tsemconv.TailscaleAPIStateKey), semconv.AttrAPIState},
		{string(tsemconv.TailscaleCapabilityKey), semconv.AttrCapability},
		{string(tsemconv.IoM7kniExporterCollectorNameKey), semconv.AttrCollector},
		{string(tsemconv.TailscaleDerpRegionIDKey), semconv.AttrDERPRegionID},
		{string(tsemconv.TailscaleDerpMatchKey), semconv.AttrDERPMatch},
		{string(tsemconv.TailscaleDropReasonKey), semconv.AttrDropReason},
		{string(tsemconv.TailscaleDstNodeKey), semconv.AttrDstNode},
		{string(tsemconv.TailscaleDstOsKey), semconv.AttrDstOS},
		{string(tsemconv.TailscaleDstServiceKey), semconv.AttrDstService},
		{string(tsemconv.TailscaleDstTagsKey), semconv.AttrDstTags},
		{string(tsemconv.TailscaleDstUserKey), semconv.AttrDstUser},
		{string(tsemconv.TailscaleExitNodeKey), semconv.AttrExitNode},
		{string(tsemconv.TailscaleFeatureKey), semconv.AttrFeature},
		{string(tsemconv.TailscaleFlowWindowEndKey), semconv.AttrFlowWindowEnd},
		{string(tsemconv.TailscaleFlowWindowStartKey), semconv.AttrFlowWindowStart},
		{string(tsemconv.TailscaleHealthTypeKey), semconv.AttrHealthType},
		{string(tsemconv.TailscaleNodeIDKey), semconv.AttrNodeID},
		{string(tsemconv.TailscalePathKey), semconv.AttrPath},
		{string(tsemconv.TailscalePeerProtocolClassKey), semconv.AttrPeerProtocolClass},
		{string(tsemconv.TailscalePeerRelayStateKey), semconv.AttrPeerRelayState},
		{string(tsemconv.TailscalePeerRelayTransportInKey), semconv.AttrPeerRelayTransportIn},
		{string(tsemconv.TailscalePeerRelayTransportOutKey), semconv.AttrPeerRelayTransportOut},
		{string(tsemconv.TailscalePostureImpactingKey), semconv.AttrPostureImpacting},
		{string(tsemconv.TailscalePostureNameKey), semconv.AttrPostureName},
		{string(tsemconv.TailscaleSnapshotBytesKey), semconv.AttrSnapshotBytes},
		{string(tsemconv.TailscaleSnapshotEmissionIDKey), semconv.AttrSnapshotEmissionID},
		{string(tsemconv.TailscaleSnapshotKindKey), semconv.AttrSnapshotKind},
		{string(tsemconv.TailscaleSnapshotReasonKey), semconv.AttrSnapshotReason},
		{string(tsemconv.TailscaleSnapshotRevisionKey), semconv.AttrSnapshotRevision},
		{string(tsemconv.TailscaleSnapshotSeqKey), semconv.AttrSnapshotSeq},
		{string(tsemconv.TailscaleSnapshotTotalKey), semconv.AttrSnapshotTotal},
		{string(tsemconv.TailscaleSrcNodeKey), semconv.AttrSrcNode},
		{string(tsemconv.TailscaleSrcOsKey), semconv.AttrSrcOS},
		{string(tsemconv.TailscaleSrcTagsKey), semconv.AttrSrcTags},
		{string(tsemconv.TailscaleSrcUserKey), semconv.AttrSrcUser},
		{string(tsemconv.TailscaleSubrequestKey), semconv.AttrSubrequest},
		{string(tsemconv.TailscaleTagsKey), semconv.AttrTags},
		{string(tsemconv.TailscaleTailnetKey), semconv.AttrTailnet},
		{string(tsemconv.TailscaleTrafficTypeKey), semconv.AttrTrafficType},
		{string(tsemconv.TailscaleUserKey), semconv.AttrUser},
	}
	for _, pair := range attrPairs {
		if pair.got != pair.want {
			t.Errorf("Weaver attribute key = %q, want %q", pair.got, pair.want)
		}
	}

	if tsemconv.SpanScrapeSpan != "scrape" {
		t.Errorf("SpanScrapeSpan = %q, want %q", tsemconv.SpanScrapeSpan, "scrape")
	}
	if tsemconv.SpanIngressReplaySpan != "ingress.replay" {
		t.Errorf("SpanIngressReplaySpan = %q, want ingress.replay", tsemconv.SpanIngressReplaySpan)
	}
	if tsemconv.SpanClassScrape.Value.AsString() != telemetry.SpanClassScrape ||
		tsemconv.SpanClassReceiver.Value.AsString() != telemetry.SpanClassReceiver ||
		tsemconv.SpanClassBackground.Value.AsString() != telemetry.SpanClassBackground {
		t.Errorf("SpanClass enum values drifted from telemetry.SpanClass*")
	}
}

func TestWeaverFeatureMetricsMatchCatalog(t *testing.T) {
	byName := make(map[string]metricdoc.Metric)
	for _, m := range catalog.Metrics() {
		byName[m.Name] = m
	}
	tests := []struct {
		name, unit string
		instrument metricdoc.Instrument
		attrs      []string
	}{
		{tsemconv.TailscaleAppConnectorAppsName, tsemconv.TailscaleAppConnectorAppsUnit, metricdoc.Gauge, []string{string(tsemconv.OnlineCandidatesKey)}},
		{tsemconv.TailscaleApertureGatewayFamiliesName, tsemconv.TailscaleApertureGatewayFamiliesUnit, metricdoc.Gauge, nil},
		{tsemconv.TailscaleApertureGatewaySamplesName, tsemconv.TailscaleApertureGatewaySamplesUnit, metricdoc.Gauge, nil},
		{tsemconv.TailscaleApertureQuotaBucketsName, tsemconv.TailscaleApertureQuotaBucketsUnit, metricdoc.Gauge, []string{string(tsemconv.BalanceBandKey)}},
		{tsemconv.TailscaleApertureQuotaPausedName, tsemconv.TailscaleApertureQuotaPausedUnit, metricdoc.Gauge, nil},
		{tsemconv.TailscaleApertureInflightName, tsemconv.TailscaleApertureInflightUnit, metricdoc.UpDownCounter, nil},
		{tsemconv.TailscaleApertureRequestDurationName, tsemconv.TailscaleApertureRequestDurationUnit, metricdoc.Histogram, nil},
		{tsemconv.TailscaleApertureRejectedName, tsemconv.TailscaleApertureRejectedUnit, metricdoc.Counter, []string{string(tsemconv.ReasonKey)}},
		{tsemconv.TailscaleApertureDuplicatesName, tsemconv.TailscaleApertureDuplicatesUnit, metricdoc.Counter, nil},
		{tsemconv.TailscaleApertureLastReceivedTimestampName, tsemconv.TailscaleApertureLastReceivedTimestampUnit, metricdoc.Gauge, nil},
		{tsemconv.TailscaleApertureQuotaRemainingName, tsemconv.TailscaleApertureQuotaRemainingUnit, metricdoc.Gauge, []string{string(tsemconv.TailscaleApertureQuotaNameKey)}},
		{tsemconv.TailscaleApertureQuotaCapacityName, tsemconv.TailscaleApertureQuotaCapacityUnit, metricdoc.Gauge, []string{string(tsemconv.TailscaleApertureQuotaNameKey)}},
		// The gen_ai names belong to the separate GenAI registry. No local Weaver
		// copies exist, so pin the external keys on the emitted descriptor.
		{tsemconv.TailscaleApertureModelRequestsName, tsemconv.TailscaleApertureModelRequestsUnit, metricdoc.Counter, []string{"gen_ai.provider.name", "gen_ai.request.model"}},
		{tsemconv.TailscaleApertureRequestsName, tsemconv.TailscaleApertureRequestsUnit, metricdoc.Counter, []string{"gen_ai.provider.name", "gen_ai.request.model", "user_agent.name", "user.name"}},
		{tsemconv.TailscaleApertureNoCostReportedName, tsemconv.TailscaleApertureNoCostReportedUnit, metricdoc.Counter, []string{"gen_ai.provider.name", "gen_ai.request.model", "user_agent.name", "user.name"}},
		{tsemconv.TailscaleApertureTokensName, tsemconv.TailscaleApertureTokensUnit, metricdoc.Counter, []string{string(tsemconv.TokenTypeKey), "gen_ai.provider.name", "gen_ai.request.model", "user_agent.name", "user.name"}},
		{tsemconv.TailscaleApertureEstimatedCostName, tsemconv.TailscaleApertureEstimatedCostUnit, metricdoc.Counter, []string{"gen_ai.provider.name", "gen_ai.request.model", "user_agent.name", "user.name"}},
	}
	for _, want := range tests {
		got, ok := byName[want.name]
		if !ok {
			t.Errorf("%s is missing from the telemetry catalog", want.name)
			continue
		}
		gotAttrs := slices.Sorted(slices.Values(got.Attributes))
		wantAttrs := slices.Sorted(slices.Values(want.attrs))
		if got.Unit != want.unit || got.Instrument != want.instrument || !slices.Equal(gotAttrs, wantAttrs) {
			t.Errorf("%s descriptor = unit %q, instrument %q, attrs %v, want %q, %q, %v",
				want.name, got.Unit, got.Instrument, got.Attributes, want.unit, want.instrument, want.attrs)
		}
	}
}
