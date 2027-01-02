# Changelog

## [6.2.0](https://github.com/rknightion/tailscale2otel/compare/v6.1.3...v6.2.0) (2027-01-02)


### Features

* **aperture:** break usage down by model, client and caller ([#1850](https://github.com/rknightion/tailscale2otel/issues/1850)) ([f3be19e](https://github.com/rknightion/tailscale2otel/commit/f3be19e7cf8a7e77166e0b6edb5379d58265fa74))
* **aperture:** export the native gateway metrics in detail ([#1848](https://github.com/rknightion/tailscale2otel/issues/1848)) ([89ebf15](https://github.com/rknightion/tailscale2otel/commit/89ebf15aec1e25487ed47b03046263e4d8506fae))
* **grafana:** chart Aperture model speed and count a model's first calls ([#1857](https://github.com/rknightion/tailscale2otel/issues/1857)) ([ecf84dd](https://github.com/rknightion/tailscale2otel/commit/ecf84dd8917cbf3c44678be02b01c65f214affce))


### Bug Fixes

* **aperture:** apply the model restriction to gateway metrics ([#1849](https://github.com/rknightion/tailscale2otel/issues/1849)) ([8bb8bcf](https://github.com/rknightion/tailscale2otel/commit/8bb8bcf4cc68d625e136f135f1302d197e91c367))
* **console:** keep state and charts visible across themes and forced colors ([#1844](https://github.com/rknightion/tailscale2otel/issues/1844)) ([f686359](https://github.com/rknightion/tailscale2otel/commit/f6863594f5693b6aeefa9c0b95cea99f925f1252))
* **grafana:** wait for timed calls before charting Aperture speed ([#1858](https://github.com/rknightion/tailscale2otel/issues/1858)) ([bd3a84d](https://github.com/rknightion/tailscale2otel/commit/bd3a84dc239091473841595aacd166e5eb8e96b0))


### Performance

* **flowlog:** decode each connection once ([#1845](https://github.com/rknightion/tailscale2otel/issues/1845)) ([9d3f599](https://github.com/rknightion/tailscale2otel/commit/9d3f5995ff944c723ffbfb3eadb7221924d85d9d))
* **flowlogs:** hash each polled connection identity once ([#1843](https://github.com/rknightion/tailscale2otel/issues/1843)) ([99ac210](https://github.com/rknightion/tailscale2otel/commit/99ac21006e181e6b7459e90c9394d6002379b4bc))

## [6.1.3](https://github.com/rknightion/tailscale2otel/compare/v6.1.2...v6.1.3) (2026-12-29)


### Bug Fixes

* align effective configuration provenance with loading ([#1818](https://github.com/rknightion/tailscale2otel/issues/1818)) ([227f197](https://github.com/rknightion/tailscale2otel/commit/227f19710165a890eba672bc7f0c5e5e692011a1))
* ignore unused TLS configuration for plaintext OTLP over HTTP ([#1821](https://github.com/rknightion/tailscale2otel/issues/1821)) ([e2a5026](https://github.com/rknightion/tailscale2otel/commit/e2a50266623313c8aee09075dcca31a19c75fbce))
* keep collector tooltips readable near the viewport edge ([#1826](https://github.com/rknightion/tailscale2otel/issues/1826)) ([421b8c5](https://github.com/rknightion/tailscale2otel/commit/421b8c54d1088bdbdaadd8ee85f9400b9c2165bc))
* report the winning replay capacity configuration layer ([#1828](https://github.com/rknightion/tailscale2otel/issues/1828)) ([4b11f99](https://github.com/rknightion/tailscale2otel/commit/4b11f994bd970150f470203fa4ea52bcd57815a7))
* size collector popovers to the viewport and clarify pause controls ([#1815](https://github.com/rknightion/tailscale2otel/issues/1815)) ([ab3f958](https://github.com/rknightion/tailscale2otel/commit/ab3f95868db9986a4aae77102af682d4aa8ee3ff))


### Performance

* use indexed time bounds for SQLite flow pages ([#1817](https://github.com/rknightion/tailscale2otel/issues/1817)) ([d2b2fa0](https://github.com/rknightion/tailscale2otel/commit/d2b2fa088d37328e3eb6fe8c4465c234fd10f1e8))

## [6.1.2](https://github.com/rknightion/tailscale2otel/compare/v6.1.1...v6.1.2) (2026-12-27)


### Bug Fixes

* **cli,config:** exit 0 on -h/-help and accept http/protobuf OTLP protocol alias ([#1786](https://github.com/rknightion/tailscale2otel/issues/1786)) ([57fa4a5](https://github.com/rknightion/tailscale2otel/commit/57fa4a53ecee836db9c85be1b26f2e011413564f))
* **statushtml:** reapply active table filters after device and cardinality rebuilds ([#1782](https://github.com/rknightion/tailscale2otel/issues/1782)) ([5c1f9c6](https://github.com/rknightion/tailscale2otel/commit/5c1f9c6919b5946d86b17951a2c79d6277cc545f))

## [6.1.1](https://github.com/rknightion/tailscale2otel/compare/v6.1.0...v6.1.1) (2026-12-26)


### Bug Fixes

* **deploy:** align secret rollout docs, 55s stop timeouts, and Alloy v1.23.0 references ([#1771](https://github.com/rknightion/tailscale2otel/issues/1771)) ([b5fcd25](https://github.com/rknightion/tailscale2otel/commit/b5fcd251c941a35b9d84a4b5ef0483c3cf75ae88))
* keep chart and topology readouts accessible on hover ([#1764](https://github.com/rknightion/tailscale2otel/issues/1764)) ([4c64456](https://github.com/rknightion/tailscale2otel/commit/4c644564798a82d7c1e370c043e456e3853cd123))

## [6.1.0](https://github.com/rknightion/tailscale2otel/compare/v6.0.2...v6.1.0) (2026-12-24)


### Features

* **alerts:** add --prom-uid and --loki-uid flags to rule generator ([#1742](https://github.com/rknightion/tailscale2otel/issues/1742)) ([d475001](https://github.com/rknightion/tailscale2otel/commit/d475001169fb9697adc79449b6ab2d3c2219b98d))
* **semconv:** cover all 382 catalog metrics in Weaver registry ([#1739](https://github.com/rknightion/tailscale2otel/issues/1739)) ([6e32c7c](https://github.com/rknightion/tailscale2otel/commit/6e32c7c408eb801e4aab5f08e82b92ab3155ee80))
* **ui:** add enter-to-apply, applied-filter snapshot, loading state, and refresh button to events page ([#1748](https://github.com/rknightion/tailscale2otel/issues/1748)) ([a674f10](https://github.com/rknightion/tailscale2otel/commit/a674f108cbec84701e1658fb9885fc0ec80c7023))
* **ui:** add pause toggle and filter status announcement to events page ([#1745](https://github.com/rknightion/tailscale2otel/issues/1745)) ([9e2993e](https://github.com/rknightion/tailscale2otel/commit/9e2993e946e7c94ee5b78520805e9adc07fcb2a3))
* **ui:** let flow view pause auto-refresh and preserve keyboard focus ([#1750](https://github.com/rknightion/tailscale2otel/issues/1750)) ([9a84a43](https://github.com/rknightion/tailscale2otel/commit/9a84a4392c13bbd82498c0e4a338bf2287c841a8))
* **ui:** link status health reasons to tabs and surface permanent delivery losses ([#1751](https://github.com/rknightion/tailscale2otel/issues/1751)) ([e5529d3](https://github.com/rknightion/tailscale2otel/commit/e5529d36f10d86f727f61e1b3962aa328c36ae91))


### Bug Fixes

* **hooks:** fail pre-commit when re-staging regenerated files fails ([#1733](https://github.com/rknightion/tailscale2otel/issues/1733)) ([a374f50](https://github.com/rknightion/tailscale2otel/commit/a374f5005ecf8e07a3955608980f5204d6b8ea5e))
* **scheduler:** preserve collector timeouts when shutdown follows ([#1743](https://github.com/rknightion/tailscale2otel/issues/1743)) ([c39c6a0](https://github.com/rknightion/tailscale2otel/commit/c39c6a048d631fdae2fe7cd1a21fae38c21c0c78))
* **scheduler:** record joined real failures when shutdown cancels a tick ([#1734](https://github.com/rknightion/tailscale2otel/issues/1734)) ([2d3872e](https://github.com/rknightion/tailscale2otel/commit/2d3872e38efa26f52a121641184ca821ca6fc491))
* **ui:** expose effective theme state on theme toggle ([#1738](https://github.com/rknightion/tailscale2otel/issues/1738)) ([854b4b2](https://github.com/rknightion/tailscale2otel/commit/854b4b2583d8e7e5b4cea010a38c478fef567b77))
* **ui:** fix flow view 320px reflow, topology edge contrast, and keyboard-readable legends ([#1752](https://github.com/rknightion/tailscale2otel/issues/1752)) ([253cb0a](https://github.com/rknightion/tailscale2otel/commit/253cb0aeb0d89d09cb98dcb90d46560ecc38edaa))
* **ui:** improve flow view keyboard navigation, row buttons, and ARIA ([#1746](https://github.com/rknightion/tailscale2otel/issues/1746)) ([00cfa80](https://github.com/rknightion/tailscale2otel/commit/00cfa801b400f3764795699abfb1ece589abb5eb))
* **ui:** make status collector tooltips and run-history graphics accessible ([#1749](https://github.com/rknightion/tailscale2otel/issues/1749)) ([d4bd35e](https://github.com/rknightion/tailscale2otel/commit/d4bd35eb3a6772e21920469dba54d5d0e6d78714))
* **ui:** show failing text on status export tile and fix config headings ([#1744](https://github.com/rknightion/tailscale2otel/issues/1744)) ([683a2fd](https://github.com/rknightion/tailscale2otel/commit/683a2fdfbec6b23d0bc55527342ee4d782a48e78))


### Performance

* **flowstore:** aggregate SQLite flow query in a single scan ([#1740](https://github.com/rknightion/tailscale2otel/issues/1740)) ([6fbebd0](https://github.com/rknightion/tailscale2otel/commit/6fbebd0bd4db3c5345ae9555008d844cfe83ee3c))


### Refactoring

* remove unused exported symbols in internal packages ([#1741](https://github.com/rknightion/tailscale2otel/issues/1741)) ([7103821](https://github.com/rknightion/tailscale2otel/commit/710382106b9c2f4365037870b0b9055fc496858a))

## [6.0.2](https://github.com/rknightion/tailscale2otel/compare/v6.0.1...v6.0.2) (2026-12-24)


### Bug Fixes

* **aclpolicy:** reject null rule section when sibling section is present ([#1722](https://github.com/rknightion/tailscale2otel/issues/1722)) ([5ee9dc9](https://github.com/rknightion/tailscale2otel/commit/5ee9dc99ab07df720f9e03b0ac164549fbbeef20))
* **alerts:** age scrape staleness rules from last success timestamp ([#1727](https://github.com/rknightion/tailscale2otel/issues/1727)) ([b9f8c39](https://github.com/rknightion/tailscale2otel/commit/b9f8c39ca441200754b384189ffb312251916ff8))
* **collector:** count joined leaf and non-fatal subrequest errors in shared error counter ([#1724](https://github.com/rknightion/tailscale2otel/issues/1724)) ([46d5d57](https://github.com/rknightion/tailscale2otel/commit/46d5d573878e799a81530cb876b9a2a331bc1dc7))
* **deps:** update go dependencies ([#1716](https://github.com/rknightion/tailscale2otel/issues/1716)) ([9dbef4f](https://github.com/rknightion/tailscale2otel/commit/9dbef4ffaaeabd641650d3e6679d6c31c0f49842))

## [6.0.1](https://github.com/rknightion/tailscale2otel/compare/v6.0.0...v6.0.1) (2026-12-23)


### Bug Fixes

* **acl:** clear stale errors when the last good policy returns ([#1690](https://github.com/rknightion/tailscale2otel/issues/1690)) ([907ab01](https://github.com/rknightion/tailscale2otel/commit/907ab01c88921e6a32aff4374f2a820eaa19d435))
* **admin:** coalesce manual refreshes during a pending request ([#1707](https://github.com/rknightion/tailscale2otel/issues/1707)) ([91c1fba](https://github.com/rknightion/tailscale2otel/commit/91c1fba236163c63e09098f5b057657879d39e75))
* **config:** list kubernetes in checkpoint store remediation ([#1691](https://github.com/rknightion/tailscale2otel/issues/1691)) ([cb65bc3](https://github.com/rknightion/tailscale2otel/commit/cb65bc35d8271946c5babe55632c09468c558c97))
* **flowstore:** break port ranking ties by service ([#1701](https://github.com/rknightion/tailscale2otel/issues/1701)) ([f762e3d](https://github.com/rknightion/tailscale2otel/commit/f762e3d80d612aed884ec47a85cfa1ee352d6cfd))
* **flowstore:** cap timelines with inclusive bucket bounds ([#1694](https://github.com/rknightion/tailscale2otel/issues/1694)) ([5cf31b6](https://github.com/rknightion/tailscale2otel/commit/5cf31b680f623ed1b8f54067cc28fa6d8071773f))


### Refactoring

* **admin:** share the embedded page poller ([#1712](https://github.com/rknightion/tailscale2otel/issues/1712)) ([aec677a](https://github.com/rknightion/tailscale2otel/commit/aec677a93f67b7ed12ef0808d2fe89d1dc4b4218))
* **audit:** share the bounded schema warning gate ([#1706](https://github.com/rknightion/tailscale2otel/issues/1706)) ([b2741e2](https://github.com/rknightion/tailscale2otel/commit/b2741e253e800b61a7f3265772d3874bc5bf7ace))
* **collector:** share bounded tag rollup ranking ([#1710](https://github.com/rknightion/tailscale2otel/issues/1710)) ([a2ceed3](https://github.com/rknightion/tailscale2otel/commit/a2ceed3f298659cf1e43b621b788e04831d726f3))
* **collector:** share expiry reminder cadence ([#1696](https://github.com/rknightion/tailscale2otel/issues/1696)) ([359bf66](https://github.com/rknightion/tailscale2otel/commit/359bf66dc10a9eb0fe8a5e8fd7785e82a22a5141))
* **config:** share checkpoint projection feed gates ([#1698](https://github.com/rknightion/tailscale2otel/issues/1698)) ([d8741ac](https://github.com/rknightion/tailscale2otel/commit/d8741acf274e87ba8b6490a66f20c6ec62539308))
* **config:** share ordinary enum checks ([#1703](https://github.com/rknightion/tailscale2otel/issues/1703)) ([716881d](https://github.com/rknightion/tailscale2otel/commit/716881d8e16c7aee086c7de4808868b1e11e4c2c))
* **flowstore:** share endpoint identity and tag parsing ([#1708](https://github.com/rknightion/tailscale2otel/issues/1708)) ([3fe6817](https://github.com/rknightion/tailscale2otel/commit/3fe6817e065779ba4aff38cd5ada0cd9967471f3))
* **flowstore:** share query window and ordering ([#1704](https://github.com/rknightion/tailscale2otel/issues/1704)) ([1de9e1b](https://github.com/rknightion/tailscale2otel/commit/1de9e1b8082a1a4ea5453ffdff51786f15bb1768))
* **grafana:** reuse shared dashboard query selectors ([#1689](https://github.com/rknightion/tailscale2otel/issues/1689)) ([8fa45dc](https://github.com/rknightion/tailscale2otel/commit/8fa45dce3a9c8aa60f6e5e71f505dc3b0e90a8f6))
* **snapshot:** share lazy emitter construction ([#1711](https://github.com/rknightion/tailscale2otel/issues/1711)) ([62f6266](https://github.com/rknightion/tailscale2otel/commit/62f626653a1add8150a6c4743ddf54c8a1c84b6c))
* **webhook:** share listener lifecycle ([#1697](https://github.com/rknightion/tailscale2otel/issues/1697)) ([513ce81](https://github.com/rknightion/tailscale2otel/commit/513ce813926bd4f906672acd2f6060658d19d82f))

## [6.0.0](https://github.com/rknightion/tailscale2otel/compare/v5.9.1...v6.0.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* take the shared exporter names from the shared registry ([#1670](https://github.com/rknightion/tailscale2otel/issues/1670))

### Features

* take the shared exporter names from the shared registry ([#1670](https://github.com/rknightion/tailscale2otel/issues/1670)) ([3135a28](https://github.com/rknightion/tailscale2otel/commit/3135a280bcb43d4d80961205d30bc685bd928d79))


### Bug Fixes

* **aclpolicy:** classify some connections differently by matching ports and protocols as Tailscale does ([#1651](https://github.com/rknightion/tailscale2otel/issues/1651)) ([ccdb6fb](https://github.com/rknightion/tailscale2otel/commit/ccdb6fb821a34de0ad65a3ac4078b20dd0e0d6fd))
* **aclpolicy:** read policies as Tailscale does, and test them from its documentation ([#1661](https://github.com/rknightion/tailscale2otel/issues/1661)) ([b699bf2](https://github.com/rknightion/tailscale2otel/commit/b699bf25c9b0bc5ba22f483b1eabb4cb76b0014b))
* **ci:** let the Grafana rules job join the tailnet ([#1662](https://github.com/rknightion/tailscale2otel/issues/1662)) ([ff4ab18](https://github.com/rknightion/tailscale2otel/commit/ff4ab180c2adcf2183bc4babc0df7823ef78cf14))
* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.10.1 ([#1648](https://github.com/rknightion/tailscale2otel/issues/1648)) ([e74f30f](https://github.com/rknightion/tailscale2otel/commit/e74f30f221a84271fa3d82554a337f67e403472d))

## [5.9.1](https://github.com/rknightion/tailscale2otel/compare/v5.9.0...v5.9.1) (2026-12-21)


### Bug Fixes

* tighten redirect handling for OTLP/HTTP export and GeoIP downloads ([#1636](https://github.com/rknightion/tailscale2otel/issues/1636)) ([2a72483](https://github.com/rknightion/tailscale2otel/commit/2a724834aeb934962019f47187a072e895a52491))

## [5.9.0](https://github.com/rknightion/tailscale2otel/compare/v5.8.0...v5.9.0) (2026-12-21)


### Features

* **grafana:** show Aperture on Tailnet and infrastructure on Exporter health ([#1615](https://github.com/rknightion/tailscale2otel/issues/1615)) ([587c40f](https://github.com/rknightion/tailscale2otel/commit/587c40fc1a1cb122f329fbbc4cf469856fca3635))

## [5.8.0](https://github.com/rknightion/tailscale2otel/compare/v5.7.0...v5.8.0) (2026-12-21)


### Features

* instrument Aperture, HTTP delivery and connector health across Grafana ([#1611](https://github.com/rknightion/tailscale2otel/issues/1611)) ([0c2d52a](https://github.com/rknightion/tailscale2otel/commit/0c2d52a705604e72ee0a35d6376f4dfdfc7db708))


### Bug Fixes

* preserve telemetry and refresh state across shutdowns ([#1607](https://github.com/rknightion/tailscale2otel/issues/1607)) ([4af0f79](https://github.com/rknightion/tailscale2otel/commit/4af0f79675f5cc37f36e6388a3ec4817f080e6a2))
* **telemetry:** filter SDK resources and link durable replays ([#1608](https://github.com/rknightion/tailscale2otel/issues/1608)) ([787e670](https://github.com/rknightion/tailscale2otel/commit/787e670379f10390ac57fb855ca7265f19695c24))
* use recorder key timestamps and track policy validation drift ([#1610](https://github.com/rknightion/tailscale2otel/issues/1610)) ([58d7599](https://github.com/rknightion/tailscale2otel/commit/58d7599351a1b392ba0f6a71a93617a0c8c41d4f))

## [5.7.0](https://github.com/rknightion/tailscale2otel/compare/v5.6.1...v5.7.0) (2026-12-21)


### Features

* alert on webhook subscription coverage gaps ([#1563](https://github.com/rknightion/tailscale2otel/issues/1563)) ([814e9ef](https://github.com/rknightion/tailscale2otel/commit/814e9efc3613df066ec892f881e54a0fa1ab2394))
* **aperture:** expose webhook ingestion and receiver health ([#1605](https://github.com/rknightion/tailscale2otel/issues/1605)) ([17f925d](https://github.com/rknightion/tailscale2otel/commit/17f925dddd8e14ab2366e162102acb4d1ed470f3))
* collect aggregate local peer protocol counts on Linux ([#1587](https://github.com/rknightion/tailscale2otel/issues/1587)) ([eed1ee3](https://github.com/rknightion/tailscale2otel/commit/eed1ee3350e362ce561e1dc7c18130fa314ea28d))
* detect log stream destination enum drift ([#1560](https://github.com/rknightion/tailscale2otel/issues/1560)) ([c3eb7e9](https://github.com/rknightion/tailscale2otel/commit/c3eb7e9a4ebdbd5caf6e4c44df12a9c0b5412f21))
* detect same-count OAuth app configuration changes ([#1558](https://github.com/rknightion/tailscale2otel/issues/1558)) ([5eb2356](https://github.com/rknightion/tailscale2otel/commit/5eb2356c7b8cefe8f50a93c15e7648c498ff816d))
* **devices:** count fleet address changes and strip public posture addresses ([#1582](https://github.com/rknightion/tailscale2otel/issues/1582)) ([3b1f7ae](https://github.com/rknightion/tailscale2otel/commit/3b1f7aee9d6e6c4cd7df3403c735e2950a35c147))
* distinguish service host availability from inventory ([#1554](https://github.com/rknightion/tailscale2otel/issues/1554)) ([ccba5c3](https://github.com/rknightion/tailscale2otel/commit/ccba5c3d64135476f07dfc90cdfe3d049fad56a1))
* **grafana:** show observed federated identities per fresh keys stream ([#1586](https://github.com/rknightion/tailscale2otel/issues/1586)) ([0c0c46a](https://github.com/rknightion/tailscale2otel/commit/0c0c46a18d603bd5d85592792707f98c3c017c0d))
* **keys:** report auth key posture assignment coverage and changes ([#1583](https://github.com/rknightion/tailscale2otel/issues/1583)) ([244a8fd](https://github.com/rknightion/tailscale2otel/commit/244a8fd3f0b5add80368ab5e1e83b7a251c93e9f))
* monitor public DERP inventory on the active exporter ([#1585](https://github.com/rknightion/tailscale2otel/issues/1585)) ([52ad672](https://github.com/rknightion/tailscale2otel/commit/52ad67243a8a839eb95c4daaa93a7526d9a45710))
* receive asynchronous Aperture completion usage and estimated cost ([#1589](https://github.com/rknightion/tailscale2otel/issues/1589)) ([497305f](https://github.com/rknightion/tailscale2otel/commit/497305f602c64628e2749941a007f96c9acdcd11))
* report admin console inactivity timeout ([#1559](https://github.com/rknightion/tailscale2otel/issues/1559)) ([41cefa9](https://github.com/rknightion/tailscale2otel/commit/41cefa97dc38b66949f7afab47d43d0b7e0f526d))
* report admin console inactivity timeout ([#1559](https://github.com/rknightion/tailscale2otel/issues/1559)) ([870e759](https://github.com/rknightion/tailscale2otel/commit/870e7593e93fba82336a38a1e6251046c7fd584e))
* report declarative external sharing in policy telemetry ([#1562](https://github.com/rknightion/tailscale2otel/issues/1562)) ([4714626](https://github.com/rknightion/tailscale2otel/commit/4714626becec831f1d1b17d18a0c5093521618d9))
* report nested response additions in API drift checks ([#1532](https://github.com/rknightion/tailscale2otel/issues/1532)) ([5cb8d6a](https://github.com/rknightion/tailscale2otel/commit/5cb8d6aaf6b634d3e309f7b4dabf7072d3e701be))
* show effective subnet failover capacity ([#1548](https://github.com/rknightion/tailscale2otel/issues/1548)) ([ac0a17a](https://github.com/rknightion/tailscale2otel/commit/ac0a17a8f549409010a14c408c3ad8ab7ecca689))
* show posture compliance, transitions and time in failure ([#1566](https://github.com/rknightion/tailscale2otel/issues/1566)) ([9cf3091](https://github.com/rknightion/tailscale2otel/commit/9cf30914d21d55ce97d36ef044b5dadc68320a4f))
* support aggregate-only OAuth app inventory ([#1568](https://github.com/rknightion/tailscale2otel/issues/1568)) ([884cf81](https://github.com/rknightion/tailscale2otel/commit/884cf816364112fde0fe8ca3638eaba70242afe9))
* surface missed changelog entries in bounded reviews ([#1536](https://github.com/rknightion/tailscale2otel/issues/1536)) ([82bdceb](https://github.com/rknightion/tailscale2otel/commit/82bdcebe4d6e21653584f11d8edb462817250c6b))
* track gaps in existing coverage during changelog review ([#1520](https://github.com/rknightion/tailscale2otel/issues/1520)) ([7e6f73d](https://github.com/rknightion/tailscale2otel/commit/7e6f73d37d1a0f7c363abbbf5240296a89c3d117))
* track service renames using stable IDs ([#1569](https://github.com/rknightion/tailscale2otel/issues/1569)) ([19d0290](https://github.com/rknightion/tailscale2otel/commit/19d02909c35d544042d2db64abcca67064b0a0f5))
* visualise PeerRelay replica coverage and traffic share ([#1584](https://github.com/rknightion/tailscale2otel/issues/1584)) ([002bfd5](https://github.com/rknightion/tailscale2otel/commit/002bfd59900133a233c55311cdad26c088e725c8))


### Bug Fixes

* **aperture:** admit completion accounting only on the active replica ([#1600](https://github.com/rknightion/tailscale2otel/issues/1600)) ([819df32](https://github.com/rknightion/tailscale2otel/commit/819df3249be5a1417f5e4c28b799b1b781db640b))
* **aperture:** drain singleton accounting before the final flush ([#1606](https://github.com/rknightion/tailscale2otel/issues/1606)) ([1e97691](https://github.com/rknightion/tailscale2otel/commit/1e9769155c4011aea7efd6582baef0defb628c27))
* **ci:** give scheduled fuzz corpus uploads unique names ([#1581](https://github.com/rknightion/tailscale2otel/issues/1581)) ([4014124](https://github.com/rknightion/tailscale2otel/commit/4014124d158fc895f491326c30516b717083b896))
* clean up raw Grafana verifier pulls ([#1580](https://github.com/rknightion/tailscale2otel/issues/1580)) ([725dd08](https://github.com/rknightion/tailscale2otel/commit/725dd08dd135f2fa3fe4b0bd2760a0b3b8648630))
* **deps:** update module github.com/go-viper/mapstructure/v2 to v2.6.0 ([#1503](https://github.com/rknightion/tailscale2otel/issues/1503)) ([4db6513](https://github.com/rknightion/tailscale2otel/commit/4db65134425ae8752aa8a3701b9f6302e7daf4b3))
* **deps:** update module github.com/go-viper/mapstructure/v2 to v2.6.0 ([#1509](https://github.com/rknightion/tailscale2otel/issues/1509)) ([31c1438](https://github.com/rknightion/tailscale2otel/commit/31c1438cbe76d086eb9f6acf29c189e03d5541eb))
* **devices:** count typed public address changes in posture data ([#1603](https://github.com/rknightion/tailscale2otel/issues/1603)) ([0c1ea0b](https://github.com/rknightion/tailscale2otel/commit/0c1ea0b3a4b3cb725bd400396149d4abc6d25b30))
* **grafana:** regenerate distinct panel IDs for relay and identity rows ([#1593](https://github.com/rknightion/tailscale2otel/issues/1593)) ([a5f5d4f](https://github.com/rknightion/tailscale2otel/commit/a5f5d4f6711195736bfca333aee022c47d94ab1f))
* reconcile ingress WAL expiry after a repeated append ([#1557](https://github.com/rknightion/tailscale2otel/issues/1557)) ([297112f](https://github.com/rknightion/tailscale2otel/commit/297112f68eb86b546ff80c04cac64615cf549d35))
* **services:** recognise nodeId on service hosts ([#1604](https://github.com/rknightion/tailscale2otel/issues/1604)) ([a0ca66c](https://github.com/rknightion/tailscale2otel/commit/a0ca66c5d6b1f70837499a4013dab49a391f554d))
* validate resource keys, report key renames and alert on zero posture coverage ([#1511](https://github.com/rknightion/tailscale2otel/issues/1511)) ([6e247aa](https://github.com/rknightion/tailscale2otel/commit/6e247aa4b73ff0835ca7d14cc6d7fc12a0cd38e7))
* verify Grafana rules in the shipped API version ([#1573](https://github.com/rknightion/tailscale2otel/issues/1573)) ([815b441](https://github.com/rknightion/tailscale2otel/commit/815b44162f69c4a7ebdf8e74c0e5ce3fa382019f))


### Performance

* **grafana:** consolidate 48 health series queries into 18 requests ([#1590](https://github.com/rknightion/tailscale2otel/issues/1590)) ([de616b2](https://github.com/rknightion/tailscale2otel/commit/de616b2f233556f23fffefaf0c98f00b60b1abeb))

## [5.6.1](https://github.com/rknightion/tailscale2otel/compare/v5.6.0...v5.6.1) (2026-12-19)


### Bug Fixes

* **deps:** update go dependencies ([#1448](https://github.com/rknightion/tailscale2otel/issues/1448)) ([cbd2f9e](https://github.com/rknightion/tailscale2otel/commit/cbd2f9ec20e64e5de0ef592cc2a3e81a866cbdba))
* **deps:** update go dependencies to v0.38.0 ([#1474](https://github.com/rknightion/tailscale2otel/issues/1474)) ([80e0b6f](https://github.com/rknightion/tailscale2otel/commit/80e0b6fd828e83041dd5e67386af9c474ec1af74))
* **deps:** update module github.com/klauspost/compress to v1.21.0 ([#1445](https://github.com/rknightion/tailscale2otel/issues/1445)) ([957b9dc](https://github.com/rknightion/tailscale2otel/commit/957b9dc4355ee04072cf481024905e1d55982148))
* **deps:** update module tailscale.com/client/tailscale/v2 to v2.13.0 ([#1447](https://github.com/rknightion/tailscale2otel/issues/1447)) ([7cd0f8f](https://github.com/rknightion/tailscale2otel/commit/7cd0f8f990607648a3823c2ebfdfb8d3f44fc102))
* **deps:** update OpenTelemetry Go to 1.48.0 and stdoutlog to v1 ([#1453](https://github.com/rknightion/tailscale2otel/issues/1453)) ([b82fb8c](https://github.com/rknightion/tailscale2otel/commit/b82fb8c33bff3d26475db486419f1c5219a5dcd6))


### Performance

* **telemetry:** omit static OS, SDK and process resource attrs from logs ([#1498](https://github.com/rknightion/tailscale2otel/issues/1498)) ([157c0a3](https://github.com/rknightion/tailscale2otel/commit/157c0a3c98c9aaa93a2a44117232e4ea8ce40c9f))

## [5.6.0](https://github.com/rknightion/tailscale2otel/compare/v5.5.0...v5.6.0) (2026-12-13)


### Features

* **ui:** adopt Orbit across status, event and flow views ([#1441](https://github.com/rknightion/tailscale2otel/issues/1441)) ([65222ab](https://github.com/rknightion/tailscale2otel/commit/65222ab2274fafb5bec118f2ba6e0efafe7c3d63))


### Bug Fixes

* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.10.0 ([#1435](https://github.com/rknightion/tailscale2otel/issues/1435)) ([17c11e2](https://github.com/rknightion/tailscale2otel/commit/17c11e217a0458d6cd91025cef763b4c109d30a9))
* **deps:** update module github.com/prometheus/prometheus to v0.317.0 ([#1419](https://github.com/rknightion/tailscale2otel/issues/1419)) ([470ec06](https://github.com/rknightion/tailscale2otel/commit/470ec060aa0ce8c771138cbf49b93b1e5abe2ef2))
* **deps:** update module google.golang.org/grpc to v1.86.0 ([#1421](https://github.com/rknightion/tailscale2otel/issues/1421)) ([5726f09](https://github.com/rknightion/tailscale2otel/commit/5726f09f53a746313f6a7ffc08a0720b160acf0f))

## [5.5.0](https://github.com/rknightion/tailscale2otel/compare/v5.4.0...v5.5.0) (2026-12-11)


### Features

* **devices:** add a per-device DERP latency toggle ([#1201](https://github.com/rknightion/tailscale2otel/issues/1201)) ([a006e36](https://github.com/rknightion/tailscale2otel/commit/a006e36281f98e8aac9c64a4f97d12478a3afb4d))


### Bug Fixes

* **admin:** name failed readiness components without exposing errors ([#1206](https://github.com/rknightion/tailscale2otel/issues/1206)) ([a8e02a8](https://github.com/rknightion/tailscale2otel/commit/a8e02a8e1b8abd8e54868009e761da2ba157751f))
* **alerts:** stop three always-on tailscale2otel alerts ([#1415](https://github.com/rknightion/tailscale2otel/issues/1415)) ([772279f](https://github.com/rknightion/tailscale2otel/commit/772279fc9ec3e85290c79cc04be959e6b91dc672))
* clarify ignored blank typed environment overrides ([3971622](https://github.com/rknightion/tailscale2otel/commit/39716223197b7489508eb0888f919b532fbefe1c)), closes [#1200](https://github.com/rknightion/tailscale2otel/issues/1200)
* **config:** clamp default flow replay capacity to the checkpoint store ([5daf30c](https://github.com/rknightion/tailscale2otel/commit/5daf30c063ce486a67aac3d8b60251c7b650772c)), closes [#1095](https://github.com/rknightion/tailscale2otel/issues/1095)
* **config:** ignore blank typed environment overrides ([#1199](https://github.com/rknightion/tailscale2otel/issues/1199)) ([d1246a4](https://github.com/rknightion/tailscale2otel/commit/d1246a4375321a1a1132b22922bfb7f2f44343c9))
* **dashboards:** keep dense annotations from hiding panel series ([#1243](https://github.com/rknightion/tailscale2otel/issues/1243)) ([b694ce6](https://github.com/rknightion/tailscale2otel/commit/b694ce677383fa6dba0e4bb06de42f0a301f2c53)), closes [#1211](https://github.com/rknightion/tailscale2otel/issues/1211)
* **dashboards:** render topology panels as native tables ([#1242](https://github.com/rknightion/tailscale2otel/issues/1242)) ([5e90fe7](https://github.com/rknightion/tailscale2otel/commit/5e90fe7ecb94083fd288b1985a2fd073035ae208))
* **deps:** update github.com/tailscale/hujson digest to cb690bb ([#1289](https://github.com/rknightion/tailscale2otel/issues/1289)) ([3784ee0](https://github.com/rknightion/tailscale2otel/commit/3784ee0573dc438ef3c86180491007768f8c22bb))
* **deps:** update go dependencies ([6d2a8eb](https://github.com/rknightion/tailscale2otel/commit/6d2a8eb00d52f21b6fdc2b0e4a5805f42749fc7e))
* **deps:** update go dependencies ([#1375](https://github.com/rknightion/tailscale2otel/issues/1375)) ([c4b5ee7](https://github.com/rknightion/tailscale2otel/commit/c4b5ee7fd5a902c6efe09e9909f0f882d6af634e))
* **deps:** update go dependencies to v0.37.3 ([#1272](https://github.com/rknightion/tailscale2otel/issues/1272)) ([22910ee](https://github.com/rknightion/tailscale2otel/commit/22910eede04abc3b8015272c848f886a248dbd9d))
* **deps:** update go dependencies to v0.37.4 ([#1384](https://github.com/rknightion/tailscale2otel/issues/1384)) ([47ea5c3](https://github.com/rknightion/tailscale2otel/commit/47ea5c3d88071ed2b60e641e39153f6b3bf2acff))
* **deps:** update module go.opentelemetry.io/proto/otlp to v1.12.0 ([#1395](https://github.com/rknightion/tailscale2otel/issues/1395)) ([12cc4e9](https://github.com/rknightion/tailscale2otel/commit/12cc4e9936f9b3e44e57aef089b814d4f0dc9f8a))
* **deps:** update module go.yaml.in/yaml/v3 to v4 ([5cb58cf](https://github.com/rknightion/tailscale2otel/commit/5cb58cf30b07dd07966fa5f1082ff1bfa2905f4f))
* **deps:** update module golang.org/x/sys to v0.51.0 ([#1388](https://github.com/rknightion/tailscale2otel/issues/1388)) ([b47d589](https://github.com/rknightion/tailscale2otel/commit/b47d5891d743b383613599661820719b413ef4e2))
* **deps:** update module google.golang.org/grpc to v1.85.1 ([#1386](https://github.com/rknightion/tailscale2otel/issues/1386)) ([efa6196](https://github.com/rknightion/tailscale2otel/commit/efa61965683cde9b2073a80bb5cf27451506a7b6))
* **deps:** update module k8s.io/client-go to v0.37.4 ([#1385](https://github.com/rknightion/tailscale2otel/issues/1385)) ([034e4bb](https://github.com/rknightion/tailscale2otel/commit/034e4bb0249f9f33ad5a3ca8df625045a661d560))
* **deps:** update module modernc.org/sqlite to v1.64.0 ([#1299](https://github.com/rknightion/tailscale2otel/issues/1299)) ([cf171ec](https://github.com/rknightion/tailscale2otel/commit/cf171ec033031697de416e3af1fef491737d1522))
* emit snapshot state logs on change and daily ([206ccfd](https://github.com/rknightion/tailscale2otel/commit/206ccfd4d59035c45345ef7d854fa7f5c1dd9ac1)), closes [#1099](https://github.com/rknightion/tailscale2otel/issues/1099)
* **flowlogs:** pace poll ingestion before the log queue fills ([#1197](https://github.com/rknightion/tailscale2otel/issues/1197)) ([168e2b7](https://github.com/rknightion/tailscale2otel/commit/168e2b7e9131b2d8d3ab6ceda3c819b748a2a8f0))
* **grafana:** render active series by metric family natively ([#1194](https://github.com/rknightion/tailscale2otel/issues/1194)) ([937be4a](https://github.com/rknightion/tailscale2otel/commit/937be4a1388657bfd30e4637bba4b2a4fb1e9537))
* **headscale:** summarize inactive collectors at startup ([#1203](https://github.com/rknightion/tailscale2otel/issues/1203)) ([d6cfc36](https://github.com/rknightion/tailscale2otel/commit/d6cfc36e170cf46b4cf1fd8c1a3a0ebf3f19af09))
* **ingresswal:** preserve marker nextEntry in load and harden ExpireBefore ([#1383](https://github.com/rknightion/tailscale2otel/issues/1383)) ([1f0311c](https://github.com/rknightion/tailscale2otel/commit/1f0311cbc281e3087a1a7e246543e0b94c6600b8))
* omit rollup regions from default dashboard annotations ([3982074](https://github.com/rknightion/tailscale2otel/commit/39820743592d556f0d1dfd7ab064ec22579976ba)), closes [#807](https://github.com/rknightion/tailscale2otel/issues/807)
* retire the unreachable receiver misconfiguration signal ([#1204](https://github.com/rknightion/tailscale2otel/issues/1204)) ([ca18e73](https://github.com/rknightion/tailscale2otel/commit/ca18e73974cb479bb51fd7b02f55b0ccd922aa07))
* **telemetry:** never cover a delta effect after a failed collect ([7b00760](https://github.com/rknightion/tailscale2otel/commit/7b0076022f0146578360962e59280025020e11ee)), closes [#796](https://github.com/rknightion/tailscale2otel/issues/796)
* warn when the ingress WAL stores unfiltered bodies ([9be0b18](https://github.com/rknightion/tailscale2otel/commit/9be0b18939b74fc4203ad905479d6d03de15b90b)), closes [#1108](https://github.com/rknightion/tailscale2otel/issues/1108)
* withhold external flow names and fine geolocation ([4bd77e2](https://github.com/rknightion/tailscale2otel/commit/4bd77e2f236ff83e151cd9fab9c7e2de8f9b0c9f)), closes [#1104](https://github.com/rknightion/tailscale2otel/issues/1104)


### Performance

* **ingresswal:** stream record metadata without hydrating bodies ([d25fa0b](https://github.com/rknightion/tailscale2otel/commit/d25fa0b48416b41fa0473c3f7bbc508c856a1d1b)), closes [#795](https://github.com/rknightion/tailscale2otel/issues/795)

## [5.4.0](https://github.com/rknightion/tailscale2otel/compare/v5.3.0...v5.4.0) (2026-11-21)


### Features

* **alerts:** add flow security anomaly rules ([#1185](https://github.com/rknightion/tailscale2otel/issues/1185)) ([b1a2a94](https://github.com/rknightion/tailscale2otel/commit/b1a2a948092096b4d2d0c1ee10b7500786ff7059))


### Bug Fixes

* **acl:** remove gauges for deleted policy sections ([fb8d3fc](https://github.com/rknightion/tailscale2otel/commit/fb8d3fc179bea6ecc6234750d97f6ac58ab7c87e)), closes [#1053](https://github.com/rknightion/tailscale2otel/issues/1053)
* **apistate:** classify provider errors by HTTP status ([d8dd9ae](https://github.com/rknightion/tailscale2otel/commit/d8dd9ae50d1ace7242ade352c555a6e6cf388544)), closes [#1048](https://github.com/rknightion/tailscale2otel/issues/1048)
* **audit:** retain distinct changes during webhook cross-dedup ([1f17a59](https://github.com/rknightion/tailscale2otel/commit/1f17a5911932598b0c8bdd4b727a1b399669d92a)), closes [#1059](https://github.com/rknightion/tailscale2otel/issues/1059)
* **auth:** share digest comparison for receiver tokens ([066c111](https://github.com/rknightion/tailscale2otel/commit/066c111e6f010cd0cb1fb9f0c5f37f3c7f152710)), closes [#1094](https://github.com/rknightion/tailscale2otel/issues/1094)
* **checkpoints:** reject writes beyond the readable file limit ([c1dcffb](https://github.com/rknightion/tailscale2otel/commit/c1dcffbb724902851e1b24653a66f0f4fa8261ff)), closes [#1052](https://github.com/rknightion/tailscale2otel/issues/1052)
* **checkpoints:** reload shared state on standby promotion ([35c7204](https://github.com/rknightion/tailscale2otel/commit/35c7204d55a3179cbe48534bbbaa1485985d0dc8)), closes [#1051](https://github.com/rknightion/tailscale2otel/issues/1051)
* **collectors:** clear gauges for removed identity entities ([66261d0](https://github.com/rknightion/tailscale2otel/commit/66261d0c24f783be28ea530832fbc74bd6a30b53)), closes [#1073](https://github.com/rknightion/tailscale2otel/issues/1073)
* **collectors:** clear removed integration and log stream gauges ([f249cb5](https://github.com/rknightion/tailscale2otel/commit/f249cb50851250d855dffaf1bbdbd6007926ecfa)), closes [#1055](https://github.com/rknightion/tailscale2otel/issues/1055)
* **collectors:** clear stale service and posture gauges ([2d04e9b](https://github.com/rknightion/tailscale2otel/commit/2d04e9b5decb8c97cbf5610f9544a3dcda3c1c61)), closes [#1074](https://github.com/rknightion/tailscale2otel/issues/1074)
* **collector:** shrink windows that exceed response budgets ([e8035c5](https://github.com/rknightion/tailscale2otel/commit/e8035c5a8a6b02bc45aefb39c915c9c382ff6918)), closes [#1069](https://github.com/rknightion/tailscale2otel/issues/1069)
* **config:** recognize applied tailnet secret overrides ([f374a44](https://github.com/rknightion/tailscale2otel/commit/f374a44a02113ac4e07ea0d035ada67c132855d6)), closes [#1064](https://github.com/rknightion/tailscale2otel/issues/1064)
* **config:** reject unknown keys in list entries ([0213a28](https://github.com/rknightion/tailscale2otel/commit/0213a28c6572936d0d1db8d47fa6fc7e19265f9a)), closes [#1065](https://github.com/rknightion/tailscale2otel/issues/1065)
* **config:** reject userinfo in OTLP and GeoIP URLs ([3703c90](https://github.com/rknightion/tailscale2otel/commit/3703c90c1b866b53dd772d4b77dd7116e0736679)), closes [#1083](https://github.com/rknightion/tailscale2otel/issues/1083)
* **config:** require units for nonzero durations ([ad12428](https://github.com/rknightion/tailscale2otel/commit/ad12428fc9599cc2fc85527e5c3f4ddd36739b1f)), closes [#1063](https://github.com/rknightion/tailscale2otel/issues/1063)
* **devices:** bound subrequests and publish the device snapshot ([b4ebe7d](https://github.com/rknightion/tailscale2otel/commit/b4ebe7d3a584a7c59cec4b8874a0150088835513)), closes [#1050](https://github.com/rknightion/tailscale2otel/issues/1050)
* **flowlog:** publish unique destinations as interval snapshots ([6eb4d7a](https://github.com/rknightion/tailscale2otel/commit/6eb4d7ab985329bb7172c2cdd6da684cd791a47c)), closes [#1072](https://github.com/rknightion/tailscale2otel/issues/1072)
* **flowlogs:** retire replay identities by window position ([ce7aeb4](https://github.com/rknightion/tailscale2otel/commit/ce7aeb4aba34cdbfd2247978c6122bf52dc12f51)), closes [#1046](https://github.com/rknightion/tailscale2otel/issues/1046)
* **flowlogs:** retry replay startup cleanup ([07e411f](https://github.com/rknightion/tailscale2otel/commit/07e411f26f5ab898293b8027e76320ee3f02d84a)), closes [#1068](https://github.com/rknightion/tailscale2otel/issues/1068)
* **flowstore:** chunk row-cap eviction and isolate maintenance ([53e8ab5](https://github.com/rknightion/tailscale2otel/commit/53e8ab596e0dbc0434bc95bc0db7ed4691b6f6c9)), closes [#1090](https://github.com/rknightion/tailscale2otel/issues/1090)
* **flowstore:** delete expired rows in bounded batches ([a4c62b5](https://github.com/rknightion/tailscale2otel/commit/a4c62b557fffb4e29a7d579067ffe25921433d69)), closes [#1139](https://github.com/rknightion/tailscale2otel/issues/1139)
* **flowstore:** page by event time and sequence ([8dc7bd6](https://github.com/rknightion/tailscale2otel/commit/8dc7bd66c068a3b11cf43eee02c7dcbe824d6461)), closes [#1066](https://github.com/rknightion/tailscale2otel/issues/1066)
* **flowstore:** recover health and account for failed flushes ([0d0f048](https://github.com/rknightion/tailscale2otel/commit/0d0f0486c464592570484f7695509acf3c3d2ae5)), closes [#1070](https://github.com/rknightion/tailscale2otel/issues/1070)
* **grafana:** align colors with health and inventory semantics ([f1e609f](https://github.com/rknightion/tailscale2otel/commit/f1e609f37ff23c4a8941339efbef9e538f41fb60)), closes [#1123](https://github.com/rknightion/tailscale2otel/issues/1123)
* **grafana:** bound and separate tag chart categories ([9691a1e](https://github.com/rknightion/tailscale2otel/commit/9691a1e1b87e2fc0076c54f6503a477d2bbf6de8)), closes [#1111](https://github.com/rknightion/tailscale2otel/issues/1111)
* **grafana:** bound delivery failure ratio scales ([6590947](https://github.com/rknightion/tailscale2otel/commit/65909471bc8a013233c989266502a09e47c3493d)), closes [#1124](https://github.com/rknightion/tailscale2otel/issues/1124)
* **grafana:** compare flow byte measures on one scale ([8b9ae89](https://github.com/rknightion/tailscale2otel/commit/8b9ae892c9b0d56669f4750628e4b72156902cc5)), closes [#1121](https://github.com/rknightion/tailscale2otel/issues/1121)
* **grafana:** compare ingestion and export costs per minute ([62c56f3](https://github.com/rknightion/tailscale2otel/commit/62c56f35f8f1f5c4f87447e7cfbdc372178c7a76)), closes [#1125](https://github.com/rknightion/tailscale2otel/issues/1125)
* **grafana:** distinguish audit counts from rates ([0cec6a1](https://github.com/rknightion/tailscale2otel/commit/0cec6a15bc0472b33cb6e916392d79e169a5ea46)), closes [#1127](https://github.com/rknightion/tailscale2otel/issues/1127)
* **grafana:** join measurements into coherent entity rows ([d950c22](https://github.com/rknightion/tailscale2otel/commit/d950c228a069f5a5bff8abe6bc30b12a26632a59)), closes [#1122](https://github.com/rknightion/tailscale2otel/issues/1122)
* **grafana:** keep absence explanations out of table cells ([b76db14](https://github.com/rknightion/tailscale2otel/commit/b76db143589ed5373fd7fc6fef3eedb1b235f820)), closes [#1132](https://github.com/rknightion/tailscale2otel/issues/1132)
* **grafana:** keep absent organization cards legible ([f0fa6fa](https://github.com/rknightion/tailscale2otel/commit/f0fa6fa1e2f6a684928a0ff692bbaa151781e448)), closes [#1118](https://github.com/rknightion/tailscale2otel/issues/1118)
* **grafana:** keep default log rows compact ([3110800](https://github.com/rknightion/tailscale2otel/commit/3110800432694bddedc7479b5537d01c6e045a04)), closes [#1134](https://github.com/rknightion/tailscale2otel/issues/1134)
* **grafana:** keep table measurements visible and ordered ([22c095c](https://github.com/rknightion/tailscale2otel/commit/22c095c9a4832760190102a78801342483971ce7)), closes [#1114](https://github.com/rknightion/tailscale2otel/issues/1114)
* **grafana:** label heatmap intensity as frequency ([e90bd24](https://github.com/rknightion/tailscale2otel/commit/e90bd241197e9957ec9a04c51a208f0d4494a1f4)), closes [#1136](https://github.com/rknightion/tailscale2otel/issues/1136)
* **grafana:** limit table units to measured columns ([803303e](https://github.com/rknightion/tailscale2otel/commit/803303ea1bf760eefa067a6b9d88bb2e525e2760)), closes [#1119](https://github.com/rknightion/tailscale2otel/issues/1119)
* **grafana:** name active-series cap use as a ratio ([c2d9ad3](https://github.com/rknightion/tailscale2otel/commit/c2d9ad33d58d63ee91e33a9c5893297864b86b28)), closes [#1130](https://github.com/rknightion/tailscale2otel/issues/1130)
* **grafana:** name used scrape budget consistently ([0d7de40](https://github.com/rknightion/tailscale2otel/commit/0d7de400695b6e8472187c424260e992dbdfce65)), closes [#1128](https://github.com/rknightion/tailscale2otel/issues/1128)
* **grafana:** page the device online timeline ([e72d088](https://github.com/rknightion/tailscale2otel/commit/e72d0880f3ecd6ff17d1773c750d4d16294701e0)), closes [#1112](https://github.com/rknightion/tailscale2otel/issues/1112)
* **grafana:** preserve absence for optional sources ([85c133a](https://github.com/rknightion/tailscale2otel/commit/85c133ada0602ed3ab3b72d235433db305315ee7)), closes [#1117](https://github.com/rknightion/tailscale2otel/issues/1117)
* **grafana:** preserve distribution category names ([e2df68b](https://github.com/rknightion/tailscale2otel/commit/e2df68bf423511d6f2b3515117a5e803a2b096d1)), closes [#1120](https://github.com/rknightion/tailscale2otel/issues/1120)
* **grafana:** rank node-pair talkers with visible identities ([7a8a204](https://github.com/rknightion/tailscale2otel/commit/7a8a20478a57602947544e5a769500b5cda84c5c)), closes [#1133](https://github.com/rknightion/tailscale2otel/issues/1133)
* **grafana:** render absent threshold data neutrally ([af7f07b](https://github.com/rknightion/tailscale2otel/commit/af7f07b4b049d05d26d86a301608c2b6ce1a7f57)), closes [#1115](https://github.com/rknightion/tailscale2otel/issues/1115)
* **grafana:** render actionable trace search results ([3466445](https://github.com/rknightion/tailscale2otel/commit/3466445c7fe8a9eacfb816d7d76bc40992ed1233)), closes [#1137](https://github.com/rknightion/tailscale2otel/issues/1137)
* **grafana:** render duration rates without duration units ([797c073](https://github.com/rknightion/tailscale2otel/commit/797c073aecb5ddce01dd387f3b39a41f33d7f87f)), closes [#1135](https://github.com/rknightion/tailscale2otel/issues/1135)
* **grafana:** render populated country markers ([376afdc](https://github.com/rknightion/tailscale2otel/commit/376afdce2cbfce21b0321ada32bfeb922643525e)), closes [#1126](https://github.com/rknightion/tailscale2otel/issues/1126)
* **grafana:** show zero for disabled device flags ([a97f71a](https://github.com/rknightion/tailscale2otel/commit/a97f71a6c8dce8f8bc63d379aec734b37a367cc1)), closes [#1116](https://github.com/rknightion/tailscale2otel/issues/1116)
* **grafana:** widen the ACL evidence summary title ([f4d61fa](https://github.com/rknightion/tailscale2otel/commit/f4d61faa49279d1af19cd21db128d8a8e9876b18)), closes [#1113](https://github.com/rknightion/tailscale2otel/issues/1113)
* **helm:** restrict coordination labels to exporter pods ([2e18b9d](https://github.com/rknightion/tailscale2otel/commit/2e18b9d4474d1506c7832fd67bffbd2ffff08247)), closes [#1077](https://github.com/rknightion/tailscale2otel/issues/1077)
* **ingress:** retry WAL appends after transient storage errors ([598ebe6](https://github.com/rknightion/tailscale2otel/commit/598ebe627f9d8a598b250f0f1a1a9a4477409c33)), closes [#1138](https://github.com/rknightion/tailscale2otel/issues/1138)
* **keys:** remove gauges for deleted keys and buckets ([7163d8c](https://github.com/rknightion/tailscale2otel/commit/7163d8cf6be035a11d613e4d548805f0a0e56576)), closes [#1054](https://github.com/rknightion/tailscale2otel/issues/1054)
* **pam:** record completion for sessions first seen open ([9cd8a37](https://github.com/rknightion/tailscale2otel/commit/9cd8a37a0c3682cd75d4bb01035fc276c018739b)), closes [#1080](https://github.com/rknightion/tailscale2otel/issues/1080)
* **privacy:** filter address-suffixed node instance labels ([2d8367c](https://github.com/rknightion/tailscale2otel/commit/2d8367c697fb30fcb69a661caff4ee4e81a2e2c8)), closes [#1079](https://github.com/rknightion/tailscale2otel/issues/1079)
* **privacy:** scrub filtered identifiers from surviving span values ([dbc1cf2](https://github.com/rknightion/tailscale2otel/commit/dbc1cf2f4cad97a6b1041c50d220edfa363b2a99)), closes [#1056](https://github.com/rknightion/tailscale2otel/issues/1056)
* **release:** offer final releases to prerelease builds ([5b2d917](https://github.com/rknightion/tailscale2otel/commit/5b2d91701f996951c0cfb053c514e9e19df80f8d)), closes [#1093](https://github.com/rknightion/tailscale2otel/issues/1093)
* **release:** preserve executable modes when bumping modules ([da80f7a](https://github.com/rknightion/tailscale2otel/commit/da80f7a34ec03d2ced5ee719f12121628893ab2f)), closes [#1057](https://github.com/rknightion/tailscale2otel/issues/1057)
* **s3:** encode object paths before signing and sending ([9e951d0](https://github.com/rknightion/tailscale2otel/commit/9e951d0beda378c722f228f811108be1f378d9a3)), closes [#1081](https://github.com/rknightion/tailscale2otel/issues/1081)
* **stream:** expose durable receiver batch trace observations ([f5a1c8e](https://github.com/rknightion/tailscale2otel/commit/f5a1c8ea787e51b5b4b695823fe95b58e5fad944)), closes [#1129](https://github.com/rknightion/tailscale2otel/issues/1129)
* **telemetry:** track cumulative lifetime cardinality ([d23af10](https://github.com/rknightion/tailscale2otel/commit/d23af10acdcaec2ae991bab2afa59dff5e66e1dd)), closes [#1049](https://github.com/rknightion/tailscale2otel/issues/1049)


### Performance

* **flowlog:** batch fixed-cardinality counter emissions ([45dbc1e](https://github.com/rknightion/tailscale2otel/commit/45dbc1ebbc8c153e6a247e9329a6c1de1107fde6)), closes [#1067](https://github.com/rknightion/tailscale2otel/issues/1067)
* **flowlog:** index embedded addresses once per record ([f168674](https://github.com/rknightion/tailscale2otel/commit/f168674622784b597c8f94b3c4208fba41104e2c)), closes [#1089](https://github.com/rknightion/tailscale2otel/issues/1089)

## [5.3.0](https://github.com/rknightion/tailscale2otel/compare/v5.2.1...v5.3.0) (2026-11-11)


### Features

* **alerts:** detect stale persistent flow checkpoints ([4c84259](https://github.com/rknightion/tailscale2otel/commit/4c84259bf43a5295a69731caf8d25446877454df))
* **alerts:** report expired ingress WAL entries ([09b2280](https://github.com/rknightion/tailscale2otel/commit/09b22803aae07c82b8f9bb16a6afe6a7da6d6e91))
* **alerts:** report incomplete subrequest coverage ([9f2abc6](https://github.com/rknightion/tailscale2otel/commit/9f2abc6efa1283270cbc7b1774d04aa46e9cc85d))
* **devices:** export bounded per-device posture verdicts ([0326885](https://github.com/rknightion/tailscale2otel/commit/03268855bff6fcad43f6c302e6c76a32d606410f))
* **runtime:** expose and alert on the effective Go memory limit ([fdaa4d8](https://github.com/rknightion/tailscale2otel/commit/fdaa4d8b84c44cde5ca99c00f6f4256886a8b409))


### Bug Fixes

* **dashboards:** use Loki auto interval for audit rate ([371cd92](https://github.com/rknightion/tailscale2otel/commit/371cd92dc2822ba5069e359f7b3e2fe2bcc9348a))
* **delivery:** clamp catch-up to the shared log horizon ([5355f59](https://github.com/rknightion/tailscale2otel/commit/5355f59d5f77ccc2235eeb3532f6ffd33ec8c828))
* **deps:** move to Go 1.27.4 for GO-2026-6859 ([#1141](https://github.com/rknightion/tailscale2otel/issues/1141)) ([5897181](https://github.com/rknightion/tailscale2otel/commit/5897181909c3063dbaa69657a578177be1ba49c8))
* **deps:** update go dependencies to v0.37.2 ([#770](https://github.com/rknightion/tailscale2otel/issues/770)) ([b16d650](https://github.com/rknightion/tailscale2otel/commit/b16d6503cacdb70e4df01d41134a50b6913a5636))
* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.9.0 ([#791](https://github.com/rknightion/tailscale2otel/issues/791)) ([09a2cd7](https://github.com/rknightion/tailscale2otel/commit/09a2cd77e0800bc9b4e5f2997a502b1689dd7824))
* **deps:** update module github.com/prometheus/common to v0.73.0 ([#771](https://github.com/rknightion/tailscale2otel/issues/771)) ([ec15e0f](https://github.com/rknightion/tailscale2otel/commit/ec15e0f7a1283b3d63d1aac8192dc923cd64ff18))
* **deps:** update module github.com/prometheus/common to v0.73.1 ([#784](https://github.com/rknightion/tailscale2otel/issues/784)) ([d7a1535](https://github.com/rknightion/tailscale2otel/commit/d7a153507dd7e5ae025827af584ac5b92c56117c))
* **deps:** update module google.golang.org/grpc to v1.85.0 ([#764](https://github.com/rknightion/tailscale2otel/issues/764)) ([3a146fc](https://github.com/rknightion/tailscale2otel/commit/3a146fc8ef472db035de031d4a5ce21dfd332426))
* **deps:** update module modernc.org/sqlite to v1.61.1 ([#787](https://github.com/rknightion/tailscale2otel/issues/787)) ([61e2739](https://github.com/rknightion/tailscale2otel/commit/61e273961a97aa12d5c31e04a871c88a7222b5f8))
* **grafana:** keep connectivity ratios on consistent fleet populations ([acdce12](https://github.com/rknightion/tailscale2otel/commit/acdce128b942d8f69b1710dd6fd6955f80594fdf))
* **grafana:** scope log catch-up panels by collector ([1d321fe](https://github.com/rknightion/tailscale2otel/commit/1d321fec55ac8f6c8e499db94be7f961db714117))
* **httpretry:** share retry-after parsing with overflow-safe delays ([8ccbe4c](https://github.com/rknightion/tailscale2otel/commit/8ccbe4c10d10d78b3ed07952a8edc57723909ce1))
* **pam:** baseline cold sessions beyond log horizon ([d308d23](https://github.com/rknightion/tailscale2otel/commit/d308d23153305c0dfc93cfd8fdd23db079817373))
* raise x/net to unblock publishing and apply audit quick fixes ([#1091](https://github.com/rknightion/tailscale2otel/issues/1091)) ([d86e1ed](https://github.com/rknightion/tailscale2otel/commit/d86e1edccca06feab99bafc68c3b8026f05a2ad3))
* stop restart and failover replay sending logs Loki rejects as too old ([e997149](https://github.com/rknightion/tailscale2otel/commit/e99714980704e2710ab93097a1695eefbcbb35c8))

## [5.2.1](https://github.com/rknightion/tailscale2otel/compare/v5.2.0...v5.2.1) (2026-10-21)


### Bug Fixes

* **deps:** enforce Go 1.27.3 and distrusted CA bundles ([862bd1e](https://github.com/rknightion/tailscale2otel/commit/862bd1ef6f563e248416d9c8e1d7e9dfaec46e5f))
* **deps:** update module github.com/knadh/koanf/v2 to v2.4.0 ([#719](https://github.com/rknightion/tailscale2otel/issues/719)) ([7160cfe](https://github.com/rknightion/tailscale2otel/commit/7160cfe7dce1c343970aca87182280f53ab135aa))
* **deps:** update module github.com/prometheus/prometheus to v0.315.1 ([#730](https://github.com/rknightion/tailscale2otel/issues/730)) ([e2dabdf](https://github.com/rknightion/tailscale2otel/commit/e2dabdfb3567c74a54b6b0609acb8f91329e8678))
* **deps:** update module modernc.org/sqlite to v1.61.0 ([#729](https://github.com/rknightion/tailscale2otel/issues/729)) ([d8c7975](https://github.com/rknightion/tailscale2otel/commit/d8c79751a2055048807e14ae0a3d7fad3fac1a31))

## [5.2.0](https://github.com/rknightion/tailscale2otel/compare/v5.1.0...v5.2.0) (2026-10-13)


### Features

* **config:** acknowledge the flow store at rest; skip perm advisory on kubelet RO mounts ([45d541f](https://github.com/rknightion/tailscale2otel/commit/45d541f597f8ff41659ca3cbec97c2b5aeb07628))
* **nodemetrics:** curate sampled Service throughput with scoped dashboard ([3393e3c](https://github.com/rknightion/tailscale2otel/commit/3393e3c2d4feab34418cf8ee434f98b59d5f3679))
* **probe:** inspect OTLP HTTP acknowledgements safely ([d5f023f](https://github.com/rknightion/tailscale2otel/commit/d5f023fadc688a486d8ea9f9d9b33bfd23d92e81))
* **settings:** emit bounded route-selection modes and preserve absent values ([84ab7ca](https://github.com/rknightion/tailscale2otel/commit/84ab7ca064a4f96e125cabbff1789631530109f0))


### Bug Fixes

* **alerts:** exempt devices that cannot self-update from auto-update coverage ([a7123cf](https://github.com/rknightion/tailscale2otel/commit/a7123cf4a2d8a31f0c487270d3953e35c8c18105))
* **alerts:** scope auto-update posture rule; surface config advisories in Loki ([98d4f39](https://github.com/rknightion/tailscale2otel/commit/98d4f39fc177ffdcbcd4fee7ed712c561c24a8a6))
* **ci:** provision existing just tool for client-library tests ([9bb62a0](https://github.com/rknightion/tailscale2otel/commit/9bb62a0d1cd66996e30c62b5555d25b2a12e5c08))
* **deps:** update module github.com/klauspost/compress to v1.20.3 ([#708](https://github.com/rknightion/tailscale2otel/issues/708)) ([a4c9e68](https://github.com/rknightion/tailscale2otel/commit/a4c9e68d1e553a08f041c220d16e68e90eefdd78))
* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.8.0 ([#707](https://github.com/rknightion/tailscale2otel/issues/707)) ([453e9c8](https://github.com/rknightion/tailscale2otel/commit/453e9c808bed8434b90927a08793411189f8edec))
* **deps:** update module github.com/prometheus/common to v0.72.1 ([#706](https://github.com/rknightion/tailscale2otel/issues/706)) ([627a537](https://github.com/rknightion/tailscale2otel/commit/627a53798d400b13cbe9a1e09bb0d9718ed78155))
* **deps:** update module golang.org/x/sys to v0.49.0 ([#699](https://github.com/rknightion/tailscale2otel/issues/699)) ([c854778](https://github.com/rknightion/tailscale2otel/commit/c85477861c2f7923a34aae496442e53fda4df520))
* **docs:** gate README overview capability counts ([c071d91](https://github.com/rknightion/tailscale2otel/commit/c071d9110b02d6236d2718d3907627d7ce47f40b))
* **grafana:** anchor empty fleet summaries to observed inventory sources ([373608d](https://github.com/rknightion/tailscale2otel/commit/373608d6e03bf960a5463c0851f29dc8125c4d50))
* **grafana:** consolidate current cardinality and overflow views ([8ce801c](https://github.com/rknightion/tailscale2otel/commit/8ce801cd049f8a0c5ef531917050e4be0d60d738))
* **grafana:** count distinct metric families across reporters ([01f65be](https://github.com/rknightion/tailscale2otel/commit/01f65be9b59adc44c49f556e0f37c07989046308))
* **grafana:** distinguish missing cardinality reports from healthy zeros ([0ee91ed](https://github.com/rknightion/tailscale2otel/commit/0ee91ed681dfaa07ca92bec6f9f9cbb6322e13d0))
* **grafana:** distinguish missing exporter telemetry from healthy zeros ([2cd8d44](https://github.com/rknightion/tailscale2otel/commit/2cd8d44e55622a2a6e35c857ccdd163870e05956))
* **grafana:** enforce applicable selectors across dashboard queries ([00a9936](https://github.com/rknightion/tailscale2otel/commit/00a9936814845d5f46c4beacc410b65ed8536e0d))
* **grafana:** label route mode as historical observations ([2480a1f](https://github.com/rknightion/tailscale2otel/commit/2480a1f298ac86044d87362566bc035aae6caf4f))
* **grafana:** make OS pie legend readable with expanded navigation ([963635c](https://github.com/rknightion/tailscale2otel/commit/963635cd9bed31e888c229db44a797f373348742))
* **grafana:** scope node metrics by tailnet and provider ([67c5bf0](https://github.com/rknightion/tailscale2otel/commit/67c5bf07f3e7290236830f30c2933c37649336bc))
* **grafana:** show neutral missing process telemetry on runtime stats ([6f1797b](https://github.com/rknightion/tailscale2otel/commit/6f1797baf6a58b68e75194192f74d18e704e4797))
* **ingress:** bound permanent rejection retries and count data loss ([c30c532](https://github.com/rknightion/tailscale2otel/commit/c30c532923029be90e23e712fafae2812e362a4f))
* **review:** require complete finding totals to match events ([50cb41a](https://github.com/rknightion/tailscale2otel/commit/50cb41a27f72e973b362dfee460b00514bf91bba))
* **scripts:** report CodeRabbit finding counts in sharded review summary ([02f11c2](https://github.com/rknightion/tailscale2otel/commit/02f11c27c9223d86599895215d9d5305d2ab1b80))
* **telemetry:** attribute runtime traces and correct dashboard ownership ([760fda5](https://github.com/rknightion/tailscale2otel/commit/760fda5e7c725ae2e1f6499a77bf681bfcd49585))
* **telemetry:** bind delivery-health diagnostics in every provider ([7977987](https://github.com/rknightion/tailscale2otel/commit/79779879038c7e3ea4bd40ef6894a29350953037))
* **telemetry:** decouple ingress WAL completion from metric collection ([3f2b465](https://github.com/rknightion/tailscale2otel/commit/3f2b4658ff777cd21174fddf6be2c9d99182d884))
* **telemetry:** distrust malformed HTTP response classification ([07acc0e](https://github.com/rknightion/tailscale2otel/commit/07acc0e93b2d7dee6dca290da2da21f7fe9726da))
* **telemetry:** log only bounded classes in export failure diagnostics ([303616b](https://github.com/rknightion/tailscale2otel/commit/303616b9f79cb34262de853a748e75d959e4df79))
* **telemetry:** report hung ingress exports as retrying ([df6cd72](https://github.com/rknightion/tailscale2otel/commit/df6cd7225e175c9e739e3d9fdce2879c18f67939))

## [5.1.0](https://github.com/rknightion/tailscale2otel/compare/v5.0.4...v5.1.0) (2026-10-08)


### Features

* **dashboards:** add fleet and security visual views ([48731fd](https://github.com/rknightion/tailscale2otel/commit/48731fd1238740cd71f778d38786a9beb8cdd5ba))
* **dashboards:** add flow topology views ([4065d0e](https://github.com/rknightion/tailscale2otel/commit/4065d0ee26a75c09600aa9ff6687ba8506bdf319))
* **dashboards:** add specialist panel primitives ([f2ee3d4](https://github.com/rknightion/tailscale2otel/commit/f2ee3d45d3e6f5a0421a08d2a0e418a999a3716a))
* **dashboards:** add state and cost visualisations ([25971a7](https://github.com/rknightion/tailscale2otel/commit/25971a737b71df681c2b9e3675d7d87b83c40d6d))
* **dashboards:** diversify dashboard visualisations ([bc2fd2a](https://github.com/rknightion/tailscale2otel/commit/bc2fd2ab56706ea26c7c9746b2c56e6b502e5927))
* **dashboards:** track visualisation diversity audit ([6872e54](https://github.com/rknightion/tailscale2otel/commit/6872e54db5738a6b78551d7423860ecfcf14c120))


### Bug Fixes

* **deps:** update go dependencies to v0.37.1 ([#652](https://github.com/rknightion/tailscale2otel/issues/652)) ([2617306](https://github.com/rknightion/tailscale2otel/commit/261730611936bd2bfb20dfa4db4c0e31ee7d77c9))
* **deps:** update module github.com/grafana/otel-profiling-go to v0.7.0 ([#687](https://github.com/rknightion/tailscale2otel/issues/687)) ([6880dbd](https://github.com/rknightion/tailscale2otel/commit/6880dbd40da58890fca4d8fb5f5a46acfdbf64f0))
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.3 ([#673](https://github.com/rknightion/tailscale2otel/issues/673)) ([1076aa4](https://github.com/rknightion/tailscale2otel/commit/1076aa4da056a8b00a03a28bf43819fcf81c3676))
* **deps:** update module github.com/knadh/koanf/providers/env/v2 to v2.0.2 ([#682](https://github.com/rknightion/tailscale2otel/issues/682)) ([7fa38fa](https://github.com/rknightion/tailscale2otel/commit/7fa38fa71d77b549a9b9d2ea20851ec882dc7658))
* **deps:** update module github.com/knadh/koanf/v2 to v2.3.7 ([#654](https://github.com/rknightion/tailscale2otel/issues/654)) ([7ea4916](https://github.com/rknightion/tailscale2otel/commit/7ea491690d6776d1faef0393b2999907f3520673))
* **deps:** update module github.com/knadh/koanf/v2 to v2.3.8 ([#689](https://github.com/rknightion/tailscale2otel/issues/689)) ([d4298fb](https://github.com/rknightion/tailscale2otel/commit/d4298fba14f071e6c9b559f42b6571e01f4f9d3b))
* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.7.0 ([#669](https://github.com/rknightion/tailscale2otel/issues/669)) ([d7c4afe](https://github.com/rknightion/tailscale2otel/commit/d7c4afe83f19a38b308f39cde9ef9adb51070852))
* **deps:** update module github.com/prometheus/common to v0.72.0 ([#664](https://github.com/rknightion/tailscale2otel/issues/664)) ([c885c40](https://github.com/rknightion/tailscale2otel/commit/c885c409c06e1bc37ec8da73b9dbc22deaceb836))
* **deps:** update module go.opentelemetry.io/proto/otlp to v1.11.1 ([#671](https://github.com/rknightion/tailscale2otel/issues/671)) ([324e504](https://github.com/rknightion/tailscale2otel/commit/324e50420d8ffa910abce1286670d9047cbb4f06))
* **deps:** update module modernc.org/sqlite to v1.60.1 ([#668](https://github.com/rknightion/tailscale2otel/issues/668)) ([cc1bab7](https://github.com/rknightion/tailscale2otel/commit/cc1bab7b381df4c692c0ce1c28b77c1d08712c2a))
* **deps:** update opentelemetry to v1.47.0 and stable logs v1 ([677a905](https://github.com/rknightion/tailscale2otel/commit/677a90558735a5aa7c1a53e5715c0a0c882f878f))
* **portservice:** refresh the IANA service registry ([b4faa1d](https://github.com/rknightion/tailscale2otel/commit/b4faa1d0602fb386b4d4e8f3b88d076a63977838)), closes [#678](https://github.com/rknightion/tailscale2otel/issues/678)

## [5.0.4](https://github.com/rknightion/tailscale2otel/compare/v5.0.3...v5.0.4) (2026-09-18)


### Bug Fixes

* **alerts:** close the severity contract - validate it, and document `advisory` ([8f04a03](https://github.com/rknightion/tailscale2otel/commit/8f04a0340723400c24bffc0dc1ad28beaeff2516))
* **deps:** pin google.golang.org/grpc to v1.83.2 (CVE-2026-84445) ([f58018e](https://github.com/rknightion/tailscale2otel/commit/f58018eca851cb0b67b618b0e1a3ce225347c959))

## [5.0.3](https://github.com/rknightion/tailscale2otel/compare/v5.0.2...v5.0.3) (2026-09-18)


### Bug Fixes

* **deps:** update go dependencies ([#618](https://github.com/rknightion/tailscale2otel/issues/618)) ([cd0b961](https://github.com/rknightion/tailscale2otel/commit/cd0b96104984485d5bd8d5d845314c860dc9a4ca))
* **deps:** update module github.com/oschwald/maxminddb-golang/v2 to v2.6.0 ([#616](https://github.com/rknightion/tailscale2otel/issues/616)) ([56334cc](https://github.com/rknightion/tailscale2otel/commit/56334cc4add62f651f7ddc7ba5fe09601523107c))
* **deps:** update module google.golang.org/grpc to v1.84.0 ([#635](https://github.com/rknightion/tailscale2otel/issues/635)) ([951443e](https://github.com/rknightion/tailscale2otel/commit/951443eae47f4e53c0d4ff562ca06e20bcc9a60a))
* **deps:** update module modernc.org/sqlite to v1.59.0 ([#632](https://github.com/rknightion/tailscale2otel/issues/632)) ([9b87e46](https://github.com/rknightion/tailscale2otel/commit/9b87e46b6ae4990b3564fd16759ea7e2433c4070))
* **wal:** allow complete batched metric flushes before retrying ([423c3ae](https://github.com/rknightion/tailscale2otel/commit/423c3ae40ce7b436c952b1f20b294d054bdba828))

## [5.0.2](https://github.com/rknightion/tailscale2otel/compare/v5.0.1...v5.0.2) (2026-09-07)


### ⚠ BREAKING CHANGES

* **helm:** stop version-varying labels on the checkpoint claim template

### Bug Fixes

* **helm:** pin volumeMode on the checkpoint claim template ([d24ef9c](https://github.com/rknightion/tailscale2otel/commit/d24ef9cadd41420b4918634ca3da6fd24ee0bfe9))
* **helm:** stop version-varying labels on the checkpoint claim template ([3658371](https://github.com/rknightion/tailscale2otel/commit/36583713c1f41e7d6efe040737a2b62440ec2e7d))


### Documentation

* **helm:** chart 0.36.0 needs a one-time StatefulSet delete with persistence enabled ([9416f6a](https://github.com/rknightion/tailscale2otel/commit/9416f6aaca8433a54c54630318938a7bc78028f5))

## [5.0.1](https://github.com/rknightion/tailscale2otel/compare/v5.0.0...v5.0.1) (2026-09-07)


### Bug Fixes

* **app:** stop the ingress WAL startup drain blacking out a promoted leader ([9e72581](https://github.com/rknightion/tailscale2otel/commit/9e7258169b18944df3f92c1179d18a27b936b15d))

## [5.0.0](https://github.com/rknightion/tailscale2otel/compare/v4.0.1...v5.0.0) (2026-09-06)


### ⚠ BREAKING CHANGES

* **config:** Enabled non-loopback streaming and webhook receivers now fail startup unless every legacy or routed endpoint has its required token or secret. Credential-free loopback listeners remain supported for local-only use and warn about local injection risk. Go consumers must use github.com/rknightion/tailscale2otel/v5.

### Features

* **admin:** harden Wave 3 storage and access ([6d9c23c](https://github.com/rknightion/tailscale2otel/commit/6d9c23c32fda5d5121a062f05f632c6a0ef4323c))
* **alerts:** cover coordination leadership health ([74a8c92](https://github.com/rknightion/tailscale2otel/commit/74a8c92496a60e6ca17fdfdf38437fdf97a41c40))
* **alerts:** watch five signals that nothing alerted on ([7841543](https://github.com/rknightion/tailscale2otel/commit/7841543ff693c90a256e905989b415d0b11f8705))
* **app:** wire wave 1 runtime controls ([1de673f](https://github.com/rknightion/tailscale2otel/commit/1de673f181ccadbd5c8d8b5c9cc86e66ca7ea1cc))
* **checkpoint:** persist cursors in Kubernetes ([ed38f70](https://github.com/rknightion/tailscale2otel/commit/ed38f70e29292679addef5f06898cc931a8603cb))
* **collectors:** configure dedup capacities ([1209ff3](https://github.com/rknightion/tailscale2otel/commit/1209ff328b1b51c84373f335528cbc42909f9b49))
* **collectors:** quiet expiry warning cadence ([72fb042](https://github.com/rknightion/tailscale2otel/commit/72fb042d3aef3bf3e9932c9a633a0e6b452a251c))
* **config:** add fleet discovery and operator forecasts ([882b4cf](https://github.com/rknightion/tailscale2otel/commit/882b4cf25183f32eb022a536746dcaa11c07fa8c))
* **config:** freeze PAM tailnet and session-log configuration seams ([7f4cbfa](https://github.com/rknightion/tailscale2otel/commit/7f4cbfad7e7c940f1e0dd98fbac16a1f5ff80fee))
* **config:** freeze wave 1 configuration ([f54548a](https://github.com/rknightion/tailscale2otel/commit/f54548a2e1a8542599ba4816ee7206a73ff63630))
* **config:** freeze Wave 3 configuration seams ([992c3e3](https://github.com/rknightion/tailscale2otel/commit/992c3e3dd7af994433c1c882221bfd2c078955d7))
* **config:** require credentials for network receivers ([69ca527](https://github.com/rknightion/tailscale2otel/commit/69ca527919aee27e68ceb2e15af257cbc595e77f))
* **console:** adopt design system v2 ([05a1c9c](https://github.com/rknightion/tailscale2otel/commit/05a1c9c1f56c41e4a911b0ab38d3b52ad6a98152))
* **coordination:** add Kubernetes Lease leadership ([1195f4b](https://github.com/rknightion/tailscale2otel/commit/1195f4b521d6b5440258e8f046ab8cc868379048))
* **coordination:** label the leader pod and let standbys be Ready ([06522af](https://github.com/rknightion/tailscale2otel/commit/06522af4b02b74b2136f13b79244ed826f843b99))
* **dashboards:** regroup operational surfaces ([1ea4b8b](https://github.com/rknightion/tailscale2otel/commit/1ea4b8b74d48b0f6be1bfc721941f912993cc34d))
* **devices:** bound posture attribute cardinality ([06e7fc7](https://github.com/rknightion/tailscale2otel/commit/06e7fc7e2010f523c5ad3fb6bb5019ac8ce47acf))
* **dev:** shard CodeRabbit pre-commit review ([322f1e8](https://github.com/rknightion/tailscale2otel/commit/322f1e82074b908b740a2404294e943aa09c3ca7))
* **headscale:** honor retry and rate limits ([7292f5a](https://github.com/rknightion/tailscale2otel/commit/7292f5a7e99b32f2eaaf29cfe5963d63fbd916a5))
* **helm:** add extraContainers for sidecars alongside the exporter ([31b7c31](https://github.com/rknightion/tailscale2otel/commit/31b7c31dacf8bd713bc14f2fd3d40dfd7df15b65))
* **helm:** per-replica persistent state for coordinated replicas ([5d966fe](https://github.com/rknightion/tailscale2otel/commit/5d966fe82759fb1a6c8fc9222b1b7d4e4e261133))
* **helm:** route leader-only Services by the role label ([522f662](https://github.com/rknightion/tailscale2otel/commit/522f6621f604b4122e78e226610e96d7f5d8d7bf))
* **helm:** support coordinated replicas ([aea526d](https://github.com/rknightion/tailscale2otel/commit/aea526d53e38300b48b3c9200be25580b7ae7a07))
* **logstream:** expose bounded destination configuration per log type ([dbaeeb4](https://github.com/rknightion/tailscale2otel/commit/dbaeeb4f8a130c380361d76a3fb07bb1cda1412b))
* **node-metrics:** support per-tag port overrides ([e4c9e46](https://github.com/rknightion/tailscale2otel/commit/e4c9e46057e8b24b60b901505fb98cbea23b49b9))
* **observability:** complete Wave 2 lifecycle coverage ([fa6a465](https://github.com/rknightion/tailscale2otel/commit/fa6a465e44a71d57f1f8433c05af2723ae6ad620))
* **pam:** add Border0 telemetry collector ([9994c0a](https://github.com/rknightion/tailscale2otel/commit/9994c0a72c47dfeeb2961367c7e514ed6fc4e657))
* **pam:** opt-in per-session log record behind pii_filter ([c94ba92](https://github.com/rknightion/tailscale2otel/commit/c94ba92dbfa47f8f99c527cb8fc7ea9a032a8f4f))
* **pam:** select the tailnet runtime that hosts PAM telemetry ([076ac92](https://github.com/rknightion/tailscale2otel/commit/076ac9287c79427a709893c02db0ee433b5ebd80))
* **resilience:** harden Wave 3 ingestion and runtime ([f35b6ab](https://github.com/rknightion/tailscale2otel/commit/f35b6ab35367291a2229f545659e23e779c2bc7d))
* **snapshot:** freeze Wave 2 snapshot and config seams ([27c92b4](https://github.com/rknightion/tailscale2otel/commit/27c92b43853720f9271fe57e8d583e9bfaade2d6))
* **telemetry:** apply per-tailnet cardinality limits ([175e3ce](https://github.com/rknightion/tailscale2otel/commit/175e3ce9cfa246ea893ba27e556d77fe9e859193))


### Bug Fixes

* **alerts:** bound a dead leader's vote in the coordination rules ([2c40439](https://github.com/rknightion/tailscale2otel/commit/2c40439e07ed5e2822012cc33f76c2aae007dc06))
* **alerts:** emit the absolute deploy/alerts README link from the generator ([76a0b8f](https://github.com/rknightion/tailscale2otel/commit/76a0b8f7885b681a860f52984cafa70c4946e3ef))
* **alerts:** match Grafana runtime status shape ([f2e221e](https://github.com/rknightion/tailscale2otel/commit/f2e221e576c63c3dc8582c873224a3beb130e344))
* **alerts:** verify post-publication evaluations ([eb5c7fd](https://github.com/rknightion/tailscale2otel/commit/eb5c7fd1825d4872452fab234428aa21836e55a3))
* **app,tsapi:** close flow stores on failed construction and pin the org path segment ([2167354](https://github.com/rknightion/tailscale2otel/commit/2167354df142e5b1436bb02a520917e6714c0c2d))
* **app:** bound concurrent flow store shutdown ([2d84e51](https://github.com/rknightion/tailscale2otel/commit/2d84e511daf59dec2f2bd43514828db8985a6ccc))
* **app:** emit the scope-preflight metric from the heartbeat ([8634816](https://github.com/rknightion/tailscale2otel/commit/86348164c736e2db82d745d773e0eed8900d9024))
* **audit:** classify new configuration audit values ([102333f](https://github.com/rknightion/tailscale2otel/commit/102333fe49f09f362467987ed5ef9d1306281a36))
* **audit:** classify PAM configuration changes ([f339e17](https://github.com/rknightion/tailscale2otel/commit/f339e173e28afc4f671670f0f10d1f9d0e691b9b))
* **auth:** implement workload identity exchange contract ([5b55617](https://github.com/rknightion/tailscale2otel/commit/5b5561734a9fc5f04de10186173d10779018043a))
* **auto-rc:** restore checks:read — reusable permissions validate at startup ([86c3e84](https://github.com/rknightion/tailscale2otel/commit/86c3e847879fc48fd4b9dfe1d63af4719a969613))
* **checkpoint:** reconcile markerless rollback writes ([0513e63](https://github.com/rknightion/tailscale2otel/commit/0513e636ae2f2ebcc1c74e8149fb62e25779ebf3))
* **checkpoint:** reconcile rollback-era legacy writes ([47f16b8](https://github.com/rknightion/tailscale2otel/commit/47f16b86d01f6da32f72185cec471d03d2ecd1b0))
* **checkpoint:** restart after uncertain Kubernetes writes ([976cc00](https://github.com/rknightion/tailscale2otel/commit/976cc00c1f004922d1cec5936987abfa01f6f67b))
* **checkpoint:** shard Kubernetes checkpoint state ([2901c12](https://github.com/rknightion/tailscale2otel/commit/2901c12e4ba66ab386335aa20008ed3d5d92acec))
* **ci:** give the tailnet-join workflows their own WIF secret ([810ef36](https://github.com/rknightion/tailscale2otel/commit/810ef36acd5809c91f769cc9bb07a710e2320484))
* **ci:** make clientlib drift verdicts explicit ([37c941b](https://github.com/rknightion/tailscale2otel/commit/37c941bc72d6f5ba34c7c8eff52bcf1e487d836a))
* **ci:** repin rknightion/.github refs to v1.9.7 so Renovate can track them ([35ddeb1](https://github.com/rknightion/tailscale2otel/commit/35ddeb1550885d6aea4513fe368e9082c650fa57))
* **ci:** unbreak the release pipeline and stop :main freezing on infra failure ([daf81d8](https://github.com/rknightion/tailscale2otel/commit/daf81d86c5fe2bc4679e5dbd481b44d525d7d1d6))
* **config:** make secret source conflicts explicit ([1513eb1](https://github.com/rknightion/tailscale2otel/commit/1513eb145903dc15585cffaaba24feef536dd173))
* **config:** reject oversized Kubernetes checkpoints ([b0eb87a](https://github.com/rknightion/tailscale2otel/commit/b0eb87ab89d8d97fb2c3f2ff84736b9ca3990227))
* **coordination:** deduplicate handover observations ([fe3c3cc](https://github.com/rknightion/tailscale2otel/commit/fe3c3cc61eaf91adb3c94b6dbea8881f8c89ef3c))
* **coordination:** expose standby process metrics ([15e4777](https://github.com/rknightion/tailscale2otel/commit/15e4777db004452d98435f1fdbf46b8fb14ed4d9))
* **coordination:** self-fence on lease replacement ([8477683](https://github.com/rknightion/tailscale2otel/commit/84776837562eb4d61d4d1ed47ef08b05cd58126c))
* **coordination:** validate retry jitter bound ([0e212ab](https://github.com/rknightion/tailscale2otel/commit/0e212ab5b5e47feb8595a10283dde7e58cbf2747))
* **deploy:** close starter and verification gaps ([d3af40f](https://github.com/rknightion/tailscale2otel/commit/d3af40f4dada7f2a50e0d7c5020a01a16d942d2b))
* **deps:** update go dependencies ([#600](https://github.com/rknightion/tailscale2otel/issues/600)) ([3ae7cb8](https://github.com/rknightion/tailscale2otel/commit/3ae7cb82074b93f2f023e0708f404f6a923ed295))
* **deps:** update go dependencies ([#610](https://github.com/rknightion/tailscale2otel/issues/610)) ([7809c8b](https://github.com/rknightion/tailscale2otel/commit/7809c8bc0e8d8fb6cf09da07b97f2942440c46db))
* **deps:** update module github.com/rknightion/tailscale2otel/v4 to v4.0.1 ([#584](https://github.com/rknightion/tailscale2otel/issues/584)) ([274dafe](https://github.com/rknightion/tailscale2otel/commit/274dafe0c76d87d0501d968feab6b417e9c74f7c))
* **deps:** update module modernc.org/sqlite to v1.58.0 ([#606](https://github.com/rknightion/tailscale2otel/issues/606)) ([50f4e77](https://github.com/rknightion/tailscale2otel/commit/50f4e772073679e7bd3b8b394999c161f249811b))
* **deps:** update v5 self-module matcher ([ef9f5ea](https://github.com/rknightion/tailscale2otel/commit/ef9f5ea76a1a4cc58a95d285921aa96a1102f15e))
* **docs:** gate alert panel-link counts ([f9a9ad4](https://github.com/rknightion/tailscale2otel/commit/f9a9ad48269171e1db30d26b1cd1c3277b88b34f))
* **flowstore:** keep legacy flow database usable ([22a023b](https://github.com/rknightion/tailscale2otel/commit/22a023b660fb57d01d08ae6799b1f5be7e52a29b))
* **headscale:** classify configured tailnet prefixes ([1fbb579](https://github.com/rknightion/tailscale2otel/commit/1fbb579fe42b9971856aced2f188a8759124a4de))
* **helm:** default coordination to release namespace ([ff444ba](https://github.com/rknightion/tailscale2otel/commit/ff444ba0e24f5e49a22cbc163b0a05543a827a9e))
* **helm:** give kubeconform the CRD schemas for ServiceMonitor ([4f60b87](https://github.com/rknightion/tailscale2otel/commit/4f60b8715b49f1d521e232828009ec6332d96d62))
* **helm:** restore the doubled braces in the CRD schema URL ([7c680b6](https://github.com/rknightion/tailscale2otel/commit/7c680b685e8ee3b20828b14044a4c8f36ff6090c))
* **ingest:** close cancellation races ([16f25e1](https://github.com/rknightion/tailscale2otel/commit/16f25e126e3cf5e76c8207696d1ecb18051a33a3))
* **observability:** address Wave 2 review findings ([a18a5dd](https://github.com/rknightion/tailscale2otel/commit/a18a5dd06f9ac9c8b84fda73bba653ded2398d5a))
* **observability:** scope the dedup overlap horizon to the poll path ([e3caac4](https://github.com/rknightion/tailscale2otel/commit/e3caac42e74b29e4475e27e3c6f6258ba71a58e9))
* **stream:** restore flow capture delay telemetry ([f825e5d](https://github.com/rknightion/tailscale2otel/commit/f825e5d5eca265c09d1784b84c41efcddc7d08dd))
* **telemetry:** guard stable instrumentation scope ([86f4b5e](https://github.com/rknightion/tailscale2otel/commit/86f4b5e6c8e8400178a6b67b7237de63f13e1932))
* **tooling:** select Grafana verification context ([630b1d7](https://github.com/rknightion/tailscale2otel/commit/630b1d7585246a0a719fb0233e69f0e6c1b61bc8))

## [4.0.1](https://github.com/rknightion/tailscale2otel/compare/v4.0.0...v4.0.1) (2026-08-27)


### Bug Fixes

* **acl:** persist revision provenance ([8b510f6](https://github.com/rknightion/tailscale2otel/commit/8b510f6864fe743e80b2ec50b4a634bff0c39e9b))
* **ci:** follow GitSync dashboard path ([e0d20a2](https://github.com/rknightion/tailscale2otel/commit/e0d20a2e3ae1f8c65d2af4cc757641abc17b93c3))
* **dashboards:** repair live signal accuracy ([d00c0ce](https://github.com/rknightion/tailscale2otel/commit/d00c0ced03c5c37bac59fe634d63e4aa8005ec0f))
* **release:** stream the latest-release response instead of buffering 64 KiB ([59bae17](https://github.com/rknightion/tailscale2otel/commit/59bae17befd156074d0ec0afc928d19bdf579c56))
* **state:** separate evidence durability from poll cursors ([66fcb05](https://github.com/rknightion/tailscale2otel/commit/66fcb05286092d841b8ffb86fd92594726b80595))

## [4.0.0](https://github.com/rknightion/tailscale2otel/compare/v3.0.0...v4.0.0) (2026-08-27)


### ⚠ BREAKING CHANGES

* improve first-run delivery experience
* move the Go module path to /v4 ahead of the 4.0.0 release
* **flowstore:** rename flows.store.path to directory and surface backend health

### Features

* **admin:** add a bounded audit and webhook event explorer ([8b655e9](https://github.com/rknightion/tailscale2otel/commit/8b655e97232a1b4eede7a3fa50dbc275375f8af5)), closes [#300](https://github.com/rknightion/tailscale2otel/issues/300)
* **admin:** add a per-tailnet selector to the status page ([306a161](https://github.com/rknightion/tailscale2otel/commit/306a161e031b7839d316b470bf6ca58a53beb074)), closes [#325](https://github.com/rknightion/tailscale2otel/issues/325)
* **admin:** add defensive HTTP headers to every admin response ([7d4aa8f](https://github.com/rknightion/tailscale2otel/commit/7d4aa8f0a695b7aca7168cfe3c8e87906588f51b)), closes [#322](https://github.com/rknightion/tailscale2otel/issues/322)
* **admin:** export the complete effective redacted configuration ([fffa889](https://github.com/rknightion/tailscale2otel/commit/fffa8897838225e9ce06dc61e016fb83f58a3078)), closes [#320](https://github.com/rknightion/tailscale2otel/issues/320)
* **admin:** generate a privacy-safe support bundle ([a7b49a6](https://github.com/rknightion/tailscale2otel/commit/a7b49a67c2edd35b736a47871c6da8a064d2ec3e)), closes [#321](https://github.com/rknightion/tailscale2otel/issues/321)
* **admin:** list active configuration advisories on the status page and API ([8491a31](https://github.com/rknightion/tailscale2otel/commit/8491a316d66ce375f6d49e9dd3ba8cdc44e16b10)), closes [#319](https://github.com/rknightion/tailscale2otel/issues/319)
* **admin:** make both embedded UIs keyboard-operable and screen-reader-legible ([66ac88d](https://github.com/rknightion/tailscale2otel/commit/66ac88dff9daa2c519d218189a23e32b9b3b4fa3)), closes [#327](https://github.com/rknightion/tailscale2otel/issues/327)
* **admin:** make UI polling single-flight, visibility-aware and backoff-capable ([1b3176a](https://github.com/rknightion/tailscale2otel/commit/1b3176a582ab012b6ebeb502ad964773086324a5)), closes [#328](https://github.com/rknightion/tailscale2otel/issues/328)
* **admin:** report actual OTLP delivery state instead of a collector proxy ([5c38fd2](https://github.com/rknightion/tailscale2otel/commit/5c38fd2906565d93832f8901d98b9a2012333ab3)), closes [#317](https://github.com/rknightion/tailscale2otel/issues/317)
* **admin:** show update availability on the status page ([e736ba2](https://github.com/rknightion/tailscale2otel/commit/e736ba219bc519b0802bf6c1dd6fdf877302a15f)), closes [#330](https://github.com/rknightion/tailscale2otel/issues/330)
* **alerts:** canonical recording rules, SLO burn-rate alerts, and approval-workflow alerts ([623240e](https://github.com/rknightion/tailscale2otel/commit/623240e8bf55b59b945cb0ec1e008e26062ce04a)), closes [#406](https://github.com/rknightion/tailscale2otel/issues/406) [#398](https://github.com/rknightion/tailscale2otel/issues/398) [#410](https://github.com/rknightion/tailscale2otel/issues/410)
* **alerts:** close the notification gap on object-store, receiver, drop and posture faults ([99c1226](https://github.com/rknightion/tailscale2otel/commit/99c12265d5d71f1cb97b3a98291043a5885826ec)), closes [#399](https://github.com/rknightion/tailscale2otel/issues/399) [#401](https://github.com/rknightion/tailscale2otel/issues/401) [#402](https://github.com/rknightion/tailscale2otel/issues/402) [#404](https://github.com/rknightion/tailscale2otel/issues/404) [#405](https://github.com/rknightion/tailscale2otel/issues/405)
* **alerts:** enable ConfigInvalid by default, and record standing Grafana push authorization ([fec022a](https://github.com/rknightion/tailscale2otel/commit/fec022ab6be0b2b1b95e77fafb4087c0788d031a))
* **alerts:** per-rule evaluation policy, runbook and panel links, and a real PromQL parser gate ([e54a4cd](https://github.com/rknightion/tailscale2otel/commit/e54a4cd2a8d83d6e9e58e0a135cd5d8b66aba9cc))
* **annotations:** publish curated tailnet events to Grafana as annotations ([8d2ab97](https://github.com/rknightion/tailscale2otel/commit/8d2ab9740ba1d5785c8e2cec3ee9c90d5358243c)), closes [#518](https://github.com/rknightion/tailscale2otel/issues/518)
* **api:** freeze availability-state, scope-class and entity-age seams ([da772f5](https://github.com/rknightion/tailscale2otel/commit/da772f5387207ead5ceab99b2b2394ef9564772e))
* **api:** restore dropped telemetry dimensions and classify API availability ([7445cc6](https://github.com/rknightion/tailscale2otel/commit/7445cc620acb049fbe02d142781a5bdd20fc5268)), closes [#411](https://github.com/rknightion/tailscale2otel/issues/411) [#412](https://github.com/rknightion/tailscale2otel/issues/412) [#413](https://github.com/rknightion/tailscale2otel/issues/413) [#414](https://github.com/rknightion/tailscale2otel/issues/414) [#415](https://github.com/rknightion/tailscale2otel/issues/415) [#416](https://github.com/rknightion/tailscale2otel/issues/416) [#417](https://github.com/rknightion/tailscale2otel/issues/417) [#418](https://github.com/rknightion/tailscale2otel/issues/418) [#419](https://github.com/rknightion/tailscale2otel/issues/419) [#420](https://github.com/rknightion/tailscale2otel/issues/420) [#421](https://github.com/rknightion/tailscale2otel/issues/421) [#425](https://github.com/rknightion/tailscale2otel/issues/425) [#426](https://github.com/rknightion/tailscale2otel/issues/426) [#427](https://github.com/rknightion/tailscale2otel/issues/427) [#428](https://github.com/rknightion/tailscale2otel/issues/428) [#429](https://github.com/rknightion/tailscale2otel/issues/429) [#430](https://github.com/rknightion/tailscale2otel/issues/430)
* **api:** version and publish the admin status/flows API contract ([fde409f](https://github.com/rknightion/tailscale2otel/commit/fde409f6c5a98bda35e2c5fe07e0d770f7facb47)), closes [#323](https://github.com/rknightion/tailscale2otel/issues/323)
* **auditlogs:** ingest the configuration-log S3 export ([2018f07](https://github.com/rknightion/tailscale2otel/commit/2018f0722731247626fa6a555187c49bd989afcf)), closes [#288](https://github.com/rknightion/tailscale2otel/issues/288)
* **catalog:** gate every signal on a declared dashboard/rule disposition ([1d2203b](https://github.com/rknightion/tailscale2otel/commit/1d2203bae9b7b0ae7c474cfbdb2cf25cfb343410)), closes [#390](https://github.com/rknightion/tailscale2otel/issues/390)
* **catalog:** gate that every emitted signal reaches a panel ([4617b10](https://github.com/rknightion/tailscale2otel/commit/4617b10ba8f36fa6eeeb4ba1ca71a74b008fd618)), closes [#526](https://github.com/rknightion/tailscale2otel/issues/526)
* **checkpoint:** use a platform-appropriate state path on native runs ([3ce3461](https://github.com/rknightion/tailscale2otel/commit/3ce346105b786d0c657cd5e3d4520c9879f51290)), closes [#336](https://github.com/rknightion/tailscale2otel/issues/336)
* **ci:** authenticate the live-contract lane with workload identity federation ([8de36d5](https://github.com/rknightion/tailscale2otel/commit/8de36d52f7c979e1e71f83d7b2997750d8eebcb1)), closes [#355](https://github.com/rknightion/tailscale2otel/issues/355)
* **ci:** check documented install commands against the real schemas ([123fe72](https://github.com/rknightion/tailscale2otel/commit/123fe7237f1f98bab4456092dbfb86bf1480e349)), closes [#445](https://github.com/rknightion/tailscale2otel/issues/445)
* **ci:** review the Tailscale changelog for new observability surfaces ([cfc60b9](https://github.com/rknightion/tailscale2otel/commit/cfc60b942bcf6fd3190c269d491ef31142eaa91f)), closes [#446](https://github.com/rknightion/tailscale2otel/issues/446)
* **ci:** watch the committed IANA service registry for staleness ([a0fdd75](https://github.com/rknightion/tailscale2otel/commit/a0fdd75835a47140686fa1412200cbcb7fb35621)), closes [#440](https://github.com/rknightion/tailscale2otel/issues/440)
* **cli:** add -preflight and -once single-cycle execution modes ([ee7e206](https://github.com/rknightion/tailscale2otel/commit/ee7e2067e84e454ede90f549938995d21519a3b0)), closes [#311](https://github.com/rknightion/tailscale2otel/issues/311)
* **cli:** add a native -healthcheck readiness probe ([4cc1bb3](https://github.com/rknightion/tailscale2otel/commit/4cc1bb318f80d9707990157ebf13e51d1468420b)), closes [#337](https://github.com/rknightion/tailscale2otel/issues/337)
* **cli:** print the effective redacted configuration and where each key came from ([355c8b1](https://github.com/rknightion/tailscale2otel/commit/355c8b147660aaa6dff4561b5af0bf9ef16225f5)), closes [#309](https://github.com/rknightion/tailscale2otel/issues/309)
* **config:** add log_format for one-record-per-line JSON logs ([c156ccd](https://github.com/rknightion/tailscale2otel/commit/c156ccdb785ed3fcb61b9f2998f65bfe8e00c8e2)), closes [#312](https://github.com/rknightion/tailscale2otel/issues/312)
* **config:** advise when a flow-cardinality key is inert under the current metrics_mode ([681fe1e](https://github.com/rknightion/tailscale2otel/commit/681fe1e355e460c62d481a4f487bfe0d3207b266)), closes [#525](https://github.com/rknightion/tailscale2otel/issues/525)
* **config:** generate a standalone JSON Schema for the application config ([b15156f](https://github.com/rknightion/tailscale2otel/commit/b15156fe46bc4889715d30c63c3fa494f2883ea2)), closes [#308](https://github.com/rknightion/tailscale2otel/issues/308)
* **config:** report every configuration diagnostic in one pass ([95da889](https://github.com/rknightion/tailscale2otel/commit/95da88933c00e363349921f64237f472fe409802)), closes [#307](https://github.com/rknightion/tailscale2otel/issues/307)
* **dashboards:** add the Kubernetes Audit tab ([0e02a05](https://github.com/rknightion/tailscale2otel/commit/0e02a05108f184e6a46a63440e0e77895f8d6717))
* **deploy:** add file-based Docker Compose secrets, and fix audit objectstore ([a544576](https://github.com/rknightion/tailscale2otel/commit/a5445768686a1439b03213bf5e6de0179e404b7a)), closes [#334](https://github.com/rknightion/tailscale2otel/issues/334)
* **deploy:** ship a validated Alloy gateway recipe ([5c422ab](https://github.com/rknightion/tailscale2otel/commit/5c422ab0de6b7f7dc68802d9243d7ea7de00574d)), closes [#363](https://github.com/rknightion/tailscale2otel/issues/363)
* **docs:** take the fleet project icon for the site logo and favicon ([a6db322](https://github.com/rknightion/tailscale2otel/commit/a6db3220c09aff21d9070ab84e505c1b84f73363))
* **docs:** take the fleet-generated social card ([4bffb6b](https://github.com/rknightion/tailscale2otel/commit/4bffb6b715b0a865312d38f874401a0485c07146))
* **enrichment:** add optional local GeoIP and ASN enrichment ([47d9e49](https://github.com/rknightion/tailscale2otel/commit/47d9e4963c7cce9de479d22b752b0afc9b30b108)), closes [#461](https://github.com/rknightion/tailscale2otel/issues/461)
* **flows:** export the filtered connection list as CSV and JSON ([cebb89d](https://github.com/rknightion/tailscale2otel/commit/cebb89dd44fa566d445ab1219f983e52357317ce)), closes [#299](https://github.com/rknightion/tailscale2otel/issues/299)
* **flows:** filter and paginate connections server-side ([86833de](https://github.com/rknightion/tailscale2otel/commit/86833de5351b1a382e34d702f96c7392fa671413)), closes [#296](https://github.com/rknightion/tailscale2otel/issues/296)
* **flows:** make flow-store capacity and memory policy configurable ([ead2f47](https://github.com/rknightion/tailscale2otel/commit/ead2f47cda562c35a13e4872ba367d68516c6d6d)), closes [#329](https://github.com/rknightion/tailscale2otel/issues/329)
* **flows:** put the flow view's state in shareable URLs ([1f32b15](https://github.com/rknightion/tailscale2otel/commit/1f32b152a99ffd3fb8497268dede61d1c0a3476f)), closes [#298](https://github.com/rknightion/tailscale2otel/issues/298)
* **flowstore:** optional SQLite persistence for multi-day /flows history ([4b25580](https://github.com/rknightion/tailscale2otel/commit/4b2558053d74d828e4dc663e19c66cb821d9175c)), closes [#294](https://github.com/rknightion/tailscale2otel/issues/294)
* **github:** replace free-form issue templates with structured forms ([ea9f9bf](https://github.com/rknightion/tailscale2otel/commit/ea9f9bf59800dffb34aebc43c5e3c9bd6356f283)), closes [#444](https://github.com/rknightion/tailscale2otel/issues/444)
* **grafana:** group the flagship's ten flat tabs into a two-level navigation ([e0e20b9](https://github.com/rknightion/tailscale2otel/commit/e0e20b9784baa4a1bf0db6eae8c56be86221268a)), closes [#495](https://github.com/rknightion/tailscale2otel/issues/495)
* **grafana:** rebuild the health dashboard around pipeline stages ([6a16821](https://github.com/rknightion/tailscale2otel/commit/6a16821ea7d687d3f087a8cb996d34029875e05b)), closes [#526](https://github.com/rknightion/tailscale2otel/issues/526)
* **grafana:** rebuild the product dashboard around domains and sub-tabs ([b3572e8](https://github.com/rknightion/tailscale2otel/commit/b3572e853dfcf2128d510a244b2db2567efd2330)), closes [#526](https://github.com/rknightion/tailscale2otel/issues/526)
* **helm:** add an opt-in Prometheus Operator PodMonitor ([e01d6c6](https://github.com/rknightion/tailscale2otel/commit/e01d6c696b7b43dd53c7bbc924f8d5ef2db9a15d)), closes [#345](https://github.com/rknightion/tailscale2otel/issues/345)
* **helm:** add an opt-in Prometheus ServiceMonitor ([9ade22f](https://github.com/rknightion/tailscale2otel/commit/9ade22f6f7ac0622d7cde6d05fa75c5fc23e1a33)), closes [#458](https://github.com/rknightion/tailscale2otel/issues/458)
* **helm:** add default-off, per-listener Services ([1e5d29a](https://github.com/rknightion/tailscale2otel/commit/1e5d29ab58b2eb8d1db4ced41806fa8080c60196)), closes [#344](https://github.com/rknightion/tailscale2otel/issues/344)
* **helm:** add first-class projected Workload Identity Federation tokens ([30589c4](https://github.com/rknightion/tailscale2otel/commit/30589c4f4026e23a8621312de6f53e6ef12432cf)), closes [#343](https://github.com/rknightion/tailscale2otel/issues/343)
* **helm:** add image digests, configurable probes, and a NetworkPolicy baseline ([15cd177](https://github.com/rknightion/tailscale2otel/commit/15cd1778fd765310ebc5947a7019027a31509262)), closes [#349](https://github.com/rknightion/tailscale2otel/issues/349) [#350](https://github.com/rknightion/tailscale2otel/issues/350) [#351](https://github.com/rknightion/tailscale2otel/issues/351)
* **helm:** add opt-in Ingress and Gateway API routes for the receivers ([9993b50](https://github.com/rknightion/tailscale2otel/commit/9993b50b0d079f7fc4c633082a5d423b81ec438d)), closes [#346](https://github.com/rknightion/tailscale2otel/issues/346)
* **helm:** add typed extraEnv and extraEnvFrom with a reserved-name policy ([b188b9a](https://github.com/rknightion/tailscale2otel/commit/b188b9aebeb40138a65df9d439c7cddd82357578)), closes [#348](https://github.com/rknightion/tailscale2otel/issues/348)
* **helm:** support externally managed application config resources ([098dbb3](https://github.com/rknightion/tailscale2otel/commit/098dbb3cc519d13e372ab6280b82dfcec54bddef)), closes [#347](https://github.com/rknightion/tailscale2otel/issues/347)
* improve first-run delivery experience ([2cf4644](https://github.com/rknightion/tailscale2otel/commit/2cf46446d5c6a7a30ea6f7d0c54d61ec9889d522))
* **ingest:** add optional durable receiver WAL ([04384a2](https://github.com/rknightion/tailscale2otel/commit/04384a20e6ae47f2ab08425907f729f4e026979b)), closes [#279](https://github.com/rknightion/tailscale2otel/issues/279)
* **ingest:** expose trust and harden receiver edges ([e88c1c5](https://github.com/rknightion/tailscale2otel/commit/e88c1c5076796672fe21cc364b2fff7ed78e84d4)), closes [#262](https://github.com/rknightion/tailscale2otel/issues/262) [#263](https://github.com/rknightion/tailscale2otel/issues/263) [#265](https://github.com/rknightion/tailscale2otel/issues/265) [#266](https://github.com/rknightion/tailscale2otel/issues/266) [#270](https://github.com/rknightion/tailscale2otel/issues/270) [#275](https://github.com/rknightion/tailscale2otel/issues/275) [#276](https://github.com/rknightion/tailscale2otel/issues/276) [#281](https://github.com/rknightion/tailscale2otel/issues/281)
* **ingest:** make event ingestion trustworthy ([6561eb7](https://github.com/rknightion/tailscale2otel/commit/6561eb75b5da6e0cbb158a6e8354c81f8b11510d)), closes [#258](https://github.com/rknightion/tailscale2otel/issues/258) [#259](https://github.com/rknightion/tailscale2otel/issues/259) [#260](https://github.com/rknightion/tailscale2otel/issues/260) [#261](https://github.com/rknightion/tailscale2otel/issues/261) [#264](https://github.com/rknightion/tailscale2otel/issues/264) [#267](https://github.com/rknightion/tailscale2otel/issues/267) [#268](https://github.com/rknightion/tailscale2otel/issues/268) [#269](https://github.com/rknightion/tailscale2otel/issues/269) [#272](https://github.com/rknightion/tailscale2otel/issues/272) [#273](https://github.com/rknightion/tailscale2otel/issues/273) [#274](https://github.com/rknightion/tailscale2otel/issues/274) [#278](https://github.com/rknightion/tailscale2otel/issues/278) [#280](https://github.com/rknightion/tailscale2otel/issues/280) [#282](https://github.com/rknightion/tailscale2otel/issues/282)
* **k8saudit:** export metrics and logs from tsrecorder Kubernetes audit data ([b61fe7a](https://github.com/rknightion/tailscale2otel/commit/b61fe7ae5e0f0c00d718f90bacd0e60cad7eb5f9)), closes [#462](https://github.com/rknightion/tailscale2otel/issues/462)
* mint release-please token from the OpenBao broker ([fec703d](https://github.com/rknightion/tailscale2otel/commit/fec703d18bf4ca042ccb93983fdc31562320c847))
* mint the docs-sync token from the OpenBao broker ([b618f04](https://github.com/rknightion/tailscale2otel/commit/b618f04885df958de551efb98e8435bc4034e972))
* **oas:** detect parameter, success-status and media-type drift ([ffb7a95](https://github.com/rknightion/tailscale2otel/commit/ffb7a9555472ecf52368dfb5330adf6cf6601279)), closes [#432](https://github.com/rknightion/tailscale2otel/issues/432)
* **objectstore:** expose provider request and cursor-health telemetry ([6709c54](https://github.com/rknightion/tailscale2otel/commit/6709c54d65968eb22dadec220cdde7e39ef3f97a)), closes [#451](https://github.com/rknightion/tailscale2otel/issues/451)
* **objectstore:** support flat copied-export layouts ([0794f61](https://github.com/rknightion/tailscale2otel/commit/0794f61a1658776888120d36a806200117aa5792)), closes [#293](https://github.com/rknightion/tailscale2otel/issues/293)
* **objectstore:** support per-tailnet storage destinations and credentials ([ddef918](https://github.com/rknightion/tailscale2otel/commit/ddef9181e92240a2e2fa783c9e89f1cb79dcd4e2)), closes [#284](https://github.com/rknightion/tailscale2otel/issues/284)
* **observability:** installable alert profiles, dashboard a11y and budget gates, and deployment drift verification ([ea53c30](https://github.com/rknightion/tailscale2otel/commit/ea53c30c42d0e1bd4ab9211f5bed61fd978d28ae)), closes [#389](https://github.com/rknightion/tailscale2otel/issues/389) [#396](https://github.com/rknightion/tailscale2otel/issues/396) [#397](https://github.com/rknightion/tailscale2otel/issues/397) [#408](https://github.com/rknightion/tailscale2otel/issues/408)
* **observability:** move alerts to gcx-native manifests and close the 71-signal coverage gap ([9a3674c](https://github.com/rknightion/tailscale2otel/commit/9a3674c4ffa2c700fbddb33a409b91578818412a))
* **observability:** stop rendering unchecked security signals as healthy zeros, and compare ingestion across sources ([db37106](https://github.com/rknightion/tailscale2otel/commit/db37106cb68679564a5506e52d539e07347f07a5)), closes [#395](https://github.com/rknightion/tailscale2otel/issues/395) [#400](https://github.com/rknightion/tailscale2otel/issues/400)
* **rdns:** serve a resolved PTR name past its TTL while refreshing ([e17a3cc](https://github.com/rknightion/tailscale2otel/commit/e17a3cca439463c1997b6d1e10edac58479913c2)), closes [#297](https://github.com/rknightion/tailscale2otel/issues/297)
* **release:** read the published release back and fail when it is incomplete ([3c413e1](https://github.com/rknightion/tailscale2otel/commit/3c413e14ff1cbb1d344971aae46ec5a54c3988d0)), closes [#442](https://github.com/rknightion/tailscale2otel/issues/442)
* **s3:** support AWS container credential providers ([26bb03c](https://github.com/rknightion/tailscale2otel/commit/26bb03ceaaf321e837b5753a0de6fd8e854200be)), closes [#452](https://github.com/rknightion/tailscale2otel/issues/452)
* **telemetry:** bound log records, trace dark clients, harden /metrics ([3858408](https://github.com/rknightion/tailscale2otel/commit/38584084b9f395a48f8444d369385682a023cda9)), closes [#356](https://github.com/rknightion/tailscale2otel/issues/356) [#366](https://github.com/rknightion/tailscale2otel/issues/366) [#367](https://github.com/rknightion/tailscale2otel/issues/367) [#369](https://github.com/rknightion/tailscale2otel/issues/369) [#371](https://github.com/rknightion/tailscale2otel/issues/371) [#374](https://github.com/rknightion/tailscale2otel/issues/374) [#375](https://github.com/rknightion/tailscale2otel/issues/375) [#376](https://github.com/rknightion/tailscale2otel/issues/376) [#377](https://github.com/rknightion/tailscale2otel/issues/377) [#378](https://github.com/rknightion/tailscale2otel/issues/378) [#379](https://github.com/rknightion/tailscale2otel/issues/379)
* **telemetry:** finish the OTLP exporter core, sampling and profiling work ([0084290](https://github.com/rknightion/tailscale2otel/commit/0084290102b215ca653ce006d7766ef5273a4f49)), closes [#357](https://github.com/rknightion/tailscale2otel/issues/357) [#358](https://github.com/rknightion/tailscale2otel/issues/358) [#359](https://github.com/rknightion/tailscale2otel/issues/359) [#360](https://github.com/rknightion/tailscale2otel/issues/360) [#361](https://github.com/rknightion/tailscale2otel/issues/361) [#362](https://github.com/rknightion/tailscale2otel/issues/362) [#365](https://github.com/rknightion/tailscale2otel/issues/365) [#370](https://github.com/rknightion/tailscale2otel/issues/370) [#372](https://github.com/rknightion/tailscale2otel/issues/372) [#373](https://github.com/rknightion/tailscale2otel/issues/373) [#380](https://github.com/rknightion/tailscale2otel/issues/380) [#383](https://github.com/rknightion/tailscale2otel/issues/383) [#384](https://github.com/rknightion/tailscale2otel/issues/384)
* **tls:** reload listener certificates in place and expose expiry health ([9b92b48](https://github.com/rknightion/tailscale2otel/commit/9b92b48d5154762f8d95fb2dcd20af05daac3f06)), closes [#316](https://github.com/rknightion/tailscale2otel/issues/316)


### Bug Fixes

* **acl:** send the policy to /acl/validate, and stop 4xx reading as transient ([1e488ef](https://github.com/rknightion/tailscale2otel/commit/1e488ef2de2a3909c6976d58fc099e016b9b87ee)), closes [#523](https://github.com/rknightion/tailscale2otel/issues/523)
* **admin:** derive the status verdict from the same component state as /readyz ([3aaab59](https://github.com/rknightion/tailscale2otel/commit/3aaab590568ba0faa963cac2541cad02bbbb9a65)), closes [#318](https://github.com/rknightion/tailscale2otel/issues/318)
* **admin:** make the /events explorer keyboard- and screen-reader-legible ([25e5b2b](https://github.com/rknightion/tailscale2otel/commit/25e5b2b5eac36f0408ab50c64527a3cb01dc50f4)), closes [#512](https://github.com/rknightion/tailscale2otel/issues/512)
* **admin:** make the default landing page safely usable ([3584827](https://github.com/rknightion/tailscale2otel/commit/3584827fa621de3b1cfdf67c6b550631fadc050e)), closes [#314](https://github.com/rknightion/tailscale2otel/issues/314)
* **alerts:** 10m pending window on exporter-down and config-invalid ([b399957](https://github.com/rknightion/tailscale2otel/commit/b399957106f307481d33c5fc30804483941bf72f)), closes [#529](https://github.com/rknightion/tailscale2otel/issues/529)
* **alerts:** correct the three stale rule counts that have had CI red ([b27ed99](https://github.com/rknightion/tailscale2otel/commit/b27ed99cc32f1c8449ed58b20c52bf538f7fe85d))
* **alerts:** execErrState spells its OK state "Ok", not "OK" — corrected by a real push ([5eead5b](https://github.com/rknightion/tailscale2otel/commit/5eead5b2d8df50788960019bafdb3e2cd66a11af))
* **alerts:** key credential and auth alerts off semantics, not raw counts ([2b48098](https://github.com/rknightion/tailscale2otel/commit/2b48098010ae1017e567404c66f00c90937bc6a7))
* **api:** complete API fidelity drift contracts ([fb4f877](https://github.com/rknightion/tailscale2otel/commit/fb4f877a5c6b0a48f6cfc67eecf09342804e96fd)), closes [#422](https://github.com/rknightion/tailscale2otel/issues/422) [#423](https://github.com/rknightion/tailscale2otel/issues/423) [#424](https://github.com/rknightion/tailscale2otel/issues/424)
* apply CodeRabbit auto-fixes ([b8634c4](https://github.com/rknightion/tailscale2otel/commit/b8634c4d4571bf588436798970625e43537858c0))
* author is Rob Knight, not Rob Knighton ([54ef3c7](https://github.com/rknightion/tailscale2otel/commit/54ef3c7260d82f815b5f11a99684e34af6b1eed1))
* **catalog:** a template variable is not a panel ([c54e0df](https://github.com/rknightion/tailscale2otel/commit/c54e0dfebcfad2909d45a5da55354882df55c467))
* **ci:** aggregate matrix failures before filing, so one defect files one issue ([b695f27](https://github.com/rknightion/tailscale2otel/commit/b695f270dda59bea65469162235bdb45429b9dc4)), closes [#435](https://github.com/rknightion/tailscale2otel/issues/435)
* **ci:** satisfy workflow contracts ([d8a56ad](https://github.com/rknightion/tailscale2otel/commit/d8a56ad0af5b9dacee1992b92ed4a92013a9bdd7))
* **ci:** stop two version/timing-fragile tests failing correct code ([cb07b5d](https://github.com/rknightion/tailscale2otel/commit/cb07b5ded33eff4f6559ec2250a74aa412e408d6)), closes [#521](https://github.com/rknightion/tailscale2otel/issues/521)
* **ci:** the dashboard sync reported success while publishing nothing ([f167a1c](https://github.com/rknightion/tailscale2otel/commit/f167a1ca35f086116c1712c7a02b3564657b2126)), closes [#526](https://github.com/rknightion/tailscale2otel/issues/526)
* **ci:** use a plain if in the live-contract negative case ([2aa2e03](https://github.com/rknightion/tailscale2otel/commit/2aa2e03bea60e5f5a508e0e778160c5d994d90ea))
* **config:** canonicalize listener addresses and feed bind failures to readiness ([6a113d9](https://github.com/rknightion/tailscale2otel/commit/6a113d928127cd316b8942787281673c86ac30c0)), closes [#306](https://github.com/rknightion/tailscale2otel/issues/306)
* **config:** only require a positive prometheus.max_requests_in_flight while the endpoint is on ([9df928e](https://github.com/rknightion/tailscale2otel/commit/9df928e6b1e1a8cc5b9fea3836b8d47d1c659947))
* **config:** protect object-store credentials ([3260963](https://github.com/rknightion/tailscale2otel/commit/32609631dd2d29bdce9a71a77097b0716e56fbab)), closes [#449](https://github.com/rknightion/tailscale2otel/issues/449)
* **config:** reject global objectstore in multi-tailnet mode ([c6f66b0](https://github.com/rknightion/tailscale2otel/commit/c6f66b015013b9ad11e80b85d27dc0f2b22ef135)), closes [#283](https://github.com/rknightion/tailscale2otel/issues/283)
* **config:** reject unknown YAML configuration keys ([96c5e9b](https://github.com/rknightion/tailscale2otel/commit/96c5e9b5ab3c01117d2922dfefc3d468a0e8b834)), closes [#303](https://github.com/rknightion/tailscale2otel/issues/303)
* **config:** resolve relative file paths against the config file's directory ([8154192](https://github.com/rknightion/tailscale2otel/commit/81541922a07cf59ad0437726b3a3a2d933d1874e)), closes [#310](https://github.com/rknightion/tailscale2otel/issues/310)
* **config:** validate complete, loadable TLS keypairs for every listener ([a3b96be](https://github.com/rknightion/tailscale2otel/commit/a3b96be4c7abcd7cf9f0d5cbd1d1c27f5eb7e14d)), closes [#305](https://github.com/rknightion/tailscale2otel/issues/305)
* **deploy:** align Compose and Kubernetes shutdown budgets with the staged drain ([ac58014](https://github.com/rknightion/tailscale2otel/commit/ac580149a20a0d78f77f9858a1ae7cf45a0b356b)), closes [#332](https://github.com/rknightion/tailscale2otel/issues/332)
* **deploy:** move the Compose config-file mount to an override file ([a9311a3](https://github.com/rknightion/tailscale2otel/commit/a9311a3c41dc8ca41488dfe04177a5504740c42d)), closes [#333](https://github.com/rknightion/tailscale2otel/issues/333)
* **deploy:** split the published-image Compose from the developer build ([1faaa5e](https://github.com/rknightion/tailscale2otel/commit/1faaa5eb32ae198100bb2e45f0b15fb40fddca8e)), closes [#335](https://github.com/rknightion/tailscale2otel/issues/335)
* **deps:** update github.com/tailscale/hujson digest to b80ff77 ([#508](https://github.com/rknightion/tailscale2otel/issues/508)) ([6ca7c86](https://github.com/rknightion/tailscale2otel/commit/6ca7c8665c7e46c0e0cae06da02842b20d620e73))
* **deps:** update go dependencies ([#572](https://github.com/rknightion/tailscale2otel/issues/572)) ([34589ff](https://github.com/rknightion/tailscale2otel/commit/34589ff4b48f6ca3fece57e417ff65e3ac644db4))
* **deps:** update module github.com/knadh/koanf/parsers/yaml to v1.1.1 ([#535](https://github.com/rknightion/tailscale2otel/issues/535)) ([7480415](https://github.com/rknightion/tailscale2otel/commit/7480415e08440ec09f4b49f9507e77c4ec0319e0))
* **deps:** update module github.com/knadh/koanf/providers/env/v2 to v2.0.1 ([#536](https://github.com/rknightion/tailscale2otel/issues/536)) ([1ecd7dd](https://github.com/rknightion/tailscale2otel/commit/1ecd7ddd52fa05e3703e7b84a1d367a622b447df))
* **deps:** update module github.com/knadh/koanf/providers/structs to v1.0.1 ([#537](https://github.com/rknightion/tailscale2otel/issues/537)) ([44f863d](https://github.com/rknightion/tailscale2otel/commit/44f863dee7f0c1fe2dcf0186d2e5061b20be0d79))
* **deps:** update module github.com/knadh/koanf/v2 to v2.3.6 ([#538](https://github.com/rknightion/tailscale2otel/issues/538)) ([66e0992](https://github.com/rknightion/tailscale2otel/commit/66e0992feccb43afb70782f341bd997795517292))
* **deps:** update module github.com/prometheus/prometheus to v0.313.2 ([#522](https://github.com/rknightion/tailscale2otel/issues/522)) ([2a032d4](https://github.com/rknightion/tailscale2otel/commit/2a032d41811aa3e1194784396bcc36f6e1aae9fa))
* **deps:** update module go.opentelemetry.io/proto/otlp to v1.11.0 ([#499](https://github.com/rknightion/tailscale2otel/issues/499)) ([f4bf065](https://github.com/rknightion/tailscale2otel/commit/f4bf065b25ade1f1ddb5fdce490beaf9c7020133))
* **deps:** update module google.golang.org/grpc to v1.83.0 ([#520](https://github.com/rknightion/tailscale2otel/issues/520)) ([924be79](https://github.com/rknightion/tailscale2otel/commit/924be79f514bc6a9930509d631c47efc5eb15bc8))
* **deps:** update module google.golang.org/grpc to v1.83.2 ([#576](https://github.com/rknightion/tailscale2otel/issues/576)) ([391dfa0](https://github.com/rknightion/tailscale2otel/commit/391dfa098d5952aefedbf19a426fe27bd08be829))
* **deps:** update module modernc.org/sqlite to v1.56.0 ([#530](https://github.com/rknightion/tailscale2otel/issues/530)) ([93c61f5](https://github.com/rknightion/tailscale2otel/commit/93c61f587a47c04c762e9cfc1f650fb4c3dbe64b))
* **deps:** update opentelemetry to v1.46.0 / log v0.22.0 ([613d0a3](https://github.com/rknightion/tailscale2otel/commit/613d0a3f90b6dd6b42f21261df98e1f608c22020))
* **dev:** make cloud setup cross-agent compatible ([34f8f78](https://github.com/rknightion/tailscale2otel/commit/34f8f7893ba6e8d43757f18746f5ecf13c904b18))
* **flowlogs:** preserve node identity through poll dedup ([622773c](https://github.com/rknightion/tailscale2otel/commit/622773cb53b27ab4b05ebc3383db71069d1bc5e4)), closes [#257](https://github.com/rknightion/tailscale2otel/issues/257)
* **flowstore:** give pre-4.0.0 flow databases a way to be adopted ([0741792](https://github.com/rknightion/tailscale2otel/commit/0741792f7a16a18acede3d786234cda5dff21a21))
* **flowstore:** order recent rows by event time and scope them to the query window ([3de4fc7](https://github.com/rknightion/tailscale2otel/commit/3de4fc71ad879aeb4201219281012acb77b09d64)), closes [#295](https://github.com/rknightion/tailscale2otel/issues/295) [#301](https://github.com/rknightion/tailscale2otel/issues/301)
* **flows:** version policy verdicts so retained traffic cannot join to the wrong rules ([a6d14c9](https://github.com/rknightion/tailscale2otel/commit/a6d14c9af44bdf66f9b7a4a5235ac08e26b33f33)), closes [#302](https://github.com/rknightion/tailscale2otel/issues/302)
* **grafana:** give boolean panels semantic polarity and stop zero-filling absence ([be4fc7d](https://github.com/rknightion/tailscale2otel/commit/be4fc7d141a466e22031bd35d440ec991cf938d9)), closes [#385](https://github.com/rknightion/tailscale2otel/issues/385)
* **grafana:** panels referenced variables that were not in scope ([c300199](https://github.com/rknightion/tailscale2otel/commit/c30019908a25d1369a4ee41d5462fa4cc7775732)), closes [#526](https://github.com/rknightion/tailscale2otel/issues/526)
* **grafana:** the degradation row rendered on a healthy exporter ([a273aa7](https://github.com/rknightion/tailscale2otel/commit/a273aa7d64b8f654daa464f5ec9828981b283e10)), closes [#526](https://github.com/rknightion/tailscale2otel/issues/526)
* **helm:** make liveness/readiness probes follow admin TLS ([82e43b5](https://github.com/rknightion/tailscale2otel/commit/82e43b50b4ee25a7f3a35a13f972733ad88ee3ba)), closes [#342](https://github.com/rknightion/tailscale2otel/issues/342)
* **helm:** reject unknown values with a strict chart schema ([69d7746](https://github.com/rknightion/tailscale2otel/commit/69d7746685c96aef4f6f8d1bb22db3310adb8b81)), closes [#304](https://github.com/rknightion/tailscale2otel/issues/304)
* **helm:** render every Secret-typed config field into a Secret, not a ConfigMap ([a51d901](https://github.com/rknightion/tailscale2otel/commit/a51d901b9b17e8920b66a737fe0711e682d7bf04)), closes [#518](https://github.com/rknightion/tailscale2otel/issues/518)
* **helm:** stop teaching credentials on the command line ([7cd9a84](https://github.com/rknightion/tailscale2otel/commit/7cd9a8495420f2f6b969b3728f345d9375626439)), closes [#341](https://github.com/rknightion/tailscale2otel/issues/341)
* **helm:** stop the chart README drifting on every release PR ([a78961e](https://github.com/rknightion/tailscale2otel/commit/a78961e80012dc8d5dcad14751c263423de6ef87)), closes [#521](https://github.com/rknightion/tailscale2otel/issues/521)
* **metrics:** make Prometheus authentication fail closed ([5a0be19](https://github.com/rknightion/tailscale2otel/commit/5a0be19c31392fed631aa097dfe95a7514b35aee)), closes [#315](https://github.com/rknightion/tailscale2otel/issues/315)
* **oas:** parse OpenAPI 3.1 type arrays and typed maps in drift analysis ([607b32a](https://github.com/rknightion/tailscale2otel/commit/607b32aaa8d000f8ded3f54dbc838df9fa0d64a7)), closes [#431](https://github.com/rknightion/tailscale2otel/issues/431)
* **objectstore:** accept .json.zstd and .json.gzip export keys ([3df1b32](https://github.com/rknightion/tailscale2otel/commit/3df1b32634a32d6116679db63f191f4c5ec6bd3f)), closes [#496](https://github.com/rknightion/tailscale2otel/issues/496)
* **objectstore:** bound decoded ingestion work ([f969025](https://github.com/rknightion/tailscale2otel/commit/f969025543446239b0a59af80ce36ca8d394c5a0)), closes [#292](https://github.com/rknightion/tailscale2otel/issues/292)
* **objectstore:** commit objects only after complete preparation ([f3e871e](https://github.com/rknightion/tailscale2otel/commit/f3e871e0a27c36e3b4fbf3febd5cb31aca431c64)), closes [#448](https://github.com/rknightion/tailscale2otel/issues/448)
* **objectstore:** fail an object whose every row fails to decode ([4f670ab](https://github.com/rknightion/tailscale2otel/commit/4f670abb636afeed079195b9a2634b0477476269)), closes [#497](https://github.com/rknightion/tailscale2otel/issues/497)
* **objectstore:** persist bounded listing progress ([8c951e2](https://github.com/rknightion/tailscale2otel/commit/8c951e2c4c8d57ad22f83de9fb11db3f7f58c532)), closes [#285](https://github.com/rknightion/tailscale2otel/issues/285)
* **objectstore:** persist failed ingestion gaps ([bf7e92d](https://github.com/rknightion/tailscale2otel/commit/bf7e92def8c5729ac749a7f2f5169635928c34a2)), closes [#286](https://github.com/rknightion/tailscale2otel/issues/286)
* **objectstore:** stop erasing durable listing progress under a leading-slash prefix ([2fb0c45](https://github.com/rknightion/tailscale2otel/commit/2fb0c4568570fcc638c148bf460407cfc399ab58)), closes [#498](https://github.com/rknightion/tailscale2otel/issues/498)
* **objectstore:** support official export keys ([9b9f7a3](https://github.com/rknightion/tailscale2otel/commit/9b9f7a3c24ba86fab75a182646ae9195f717f4e7)), closes [#447](https://github.com/rknightion/tailscale2otel/issues/447)
* pass the JWT role explicitly for docs-sync ([cb91b11](https://github.com/rknightion/tailscale2otel/commit/cb91b1127cdcf445450cb6aeca8d40fc9cfc813a))
* **receivers:** carry trace context onto streamed flow, audit and webhook logs ([0a3536e](https://github.com/rknightion/tailscale2otel/commit/0a3536e38e0ad7f1b846b6a0621b6af33d742504))
* **release:** wait for the module proxy before GoReleaser rebuilds from it ([f59c6f4](https://github.com/rknightion/tailscale2otel/commit/f59c6f4378dc6398049f592b6d08d3af5ba419be)), closes [#254](https://github.com/rknightion/tailscale2otel/issues/254)
* **s3:** preserve configured endpoint base paths ([1e716e1](https://github.com/rknightion/tailscale2otel/commit/1e716e11fa2d0aa23e22f4845b7073619cc99cda)), closes [#290](https://github.com/rknightion/tailscale2otel/issues/290)
* **s3:** stream list responses and refuse oversized ones explicitly ([7ebdb9c](https://github.com/rknightion/tailscale2otel/commit/7ebdb9c4f4408d096f05468c60e3b11f213af515)), closes [#291](https://github.com/rknightion/tailscale2otel/issues/291)
* **security:** close 14 advisories across credentials, admission control and cache trust ([6b65274](https://github.com/rknightion/tailscale2otel/commit/6b652741909106c21fbccafbf203d90a39337a1e))
* **security:** close the EPIC-10 follow-ups across decode budgets, retries, and checkpoints ([15b1038](https://github.com/rknightion/tailscale2otel/commit/15b1038205643528545dd2a77eacf46c2190c178)), closes [#488](https://github.com/rknightion/tailscale2otel/issues/488) [#489](https://github.com/rknightion/tailscale2otel/issues/489) [#490](https://github.com/rknightion/tailscale2otel/issues/490) [#491](https://github.com/rknightion/tailscale2otel/issues/491)
* **security:** close the public hardening backlog across privacy, credentials, and build context ([476f236](https://github.com/rknightion/tailscale2otel/commit/476f236d68423f3971b9ce56e2d6ea23c808267f)), closes [#464](https://github.com/rknightion/tailscale2otel/issues/464) [#465](https://github.com/rknightion/tailscale2otel/issues/465) [#466](https://github.com/rknightion/tailscale2otel/issues/466) [#467](https://github.com/rknightion/tailscale2otel/issues/467) [#468](https://github.com/rknightion/tailscale2otel/issues/468) [#469](https://github.com/rknightion/tailscale2otel/issues/469) [#470](https://github.com/rknightion/tailscale2otel/issues/470) [#471](https://github.com/rknightion/tailscale2otel/issues/471) [#472](https://github.com/rknightion/tailscale2otel/issues/472) [#473](https://github.com/rknightion/tailscale2otel/issues/473) [#474](https://github.com/rknightion/tailscale2otel/issues/474) [#475](https://github.com/rknightion/tailscale2otel/issues/475) [#476](https://github.com/rknightion/tailscale2otel/issues/476)
* **security:** remediate 19 scan findings ([45e489c](https://github.com/rknightion/tailscale2otel/commit/45e489c148de09c8b3aa34d7581f289712aca65f))
* **selfobs:** correct object-store ingest source and byte semantics ([cc6e498](https://github.com/rknightion/tailscale2otel/commit/cc6e4985af4fd4665cfeff8fcd51ac68fe54618d)), closes [#450](https://github.com/rknightion/tailscale2otel/issues/450)
* **status:** light up api-availability for every collector, and make the status page say why ([6acd70f](https://github.com/rknightion/tailscale2otel/commit/6acd70f9972797a77cc2a22894ceef8406336c0b)), closes [#524](https://github.com/rknightion/tailscale2otel/issues/524)
* **status:** show the state of collectors that have no matrix row of their own ([8b674af](https://github.com/rknightion/tailscale2otel/commit/8b674af7e0c61962b7b1c3ce3cffa41b369a3256)), closes [#524](https://github.com/rknightion/tailscale2otel/issues/524)
* **telemetry:** bound OTLP metric export batches ([6b1093a](https://github.com/rknightion/tailscale2otel/commit/6b1093a89fd60f959d35989abc80a9e2b66722f6)), closes [#494](https://github.com/rknightion/tailscale2otel/issues/494)
* **telemetry:** stop identical target_info duplicating on every Prometheus scrape ([844f267](https://github.com/rknightion/tailscale2otel/commit/844f267ac8943788b76217d0d3e05c727c00e650)), closes [#519](https://github.com/rknightion/tailscale2otel/issues/519)


### Refactoring

* **catalog:** delete pending_panel now that every signal has a panel ([e726aad](https://github.com/rknightion/tailscale2otel/commit/e726aad757856c422e729b1ea53dd356c984dbaf)), closes [#526](https://github.com/rknightion/tailscale2otel/issues/526)
* **config:** extract the effective-config projection to a leaf package ([0d31d9f](https://github.com/rknightion/tailscale2otel/commit/0d31d9fa4dddea0782b51db642ef5cb9778bbebd))
* **flowstore:** rename flows.store.path to directory and surface backend health ([5b25a5e](https://github.com/rknightion/tailscale2otel/commit/5b25a5e534513b9161a533f3cebb7fc291d5c8f3)), closes [#294](https://github.com/rknightion/tailscale2otel/issues/294)
* **grafana:** split the dashboard generator into builder, variables and tab modules ([8f36ffd](https://github.com/rknightion/tailscale2otel/commit/8f36ffd711b2c97c02716d1c7a7ee5ec239b1df2)), closes [#495](https://github.com/rknightion/tailscale2otel/issues/495)
* **grafana:** split the flagship dashboard into a tailnet and a health artifact ([372b169](https://github.com/rknightion/tailscale2otel/commit/372b169878a7fd64705b5bfb583f07655de69b80)), closes [#526](https://github.com/rknightion/tailscale2otel/issues/526)
* **objectstore:** add provider-neutral ingestion engine ([d701ebe](https://github.com/rknightion/tailscale2otel/commit/d701ebe45ffabe34b5ccf1d3923372ff38270759)), closes [#453](https://github.com/rknightion/tailscale2otel/issues/453)
* **telemetry:** freeze one Options seam per outstanding EPIC-04 child ([1e63883](https://github.com/rknightion/tailscale2otel/commit/1e63883f7d7d50017f101e24711090b59be515f4))


### Build System

* move the Go module path to /v4 ahead of the 4.0.0 release ([4374b06](https://github.com/rknightion/tailscale2otel/commit/4374b065b3a54ae4e1538393c07a2d21726418ad)), closes [#521](https://github.com/rknightion/tailscale2otel/issues/521)

## [3.0.0](https://github.com/rknightion/tailscale2otel/compare/v2.0.2...v3.0.0) (2026-07-25)


### ⚠ BREAKING CHANGES

* move the module path to /v3 and guard the next major
* **flowlog:** cardinality.flow.destination_service is removed and tailscale.dst.service is emitted unconditionally on both flow metric families. The rollup families already carried it ungated, so the toggle only ever governed the raw ones — the same dimension appeared or vanished with metrics_mode. Its value space is a fixed IANA registry rather than the ephemeral port range, so gating it bought little. An existing destination_service: in a config file is silently ignored (unknown YAML keys are); a stale TS2OTEL_CARDINALITY__FLOW__DESTINATION_SERVICE raises the unknown-variable advisory at startup. Deployments on metrics_mode all/both gain the label on tailscale.network.io/packets, which changes those series' identity.
* **admin:** pii_filter no longer applies to the /flows view or /api/flows.json. An operator who set e.g. pii_filter.emails: false previously saw no user attached to any flow on the admin page, and will now see them; the same holds for hostnames, tailscale_ips and external_ips. Exported telemetry is unchanged — the filter governs it exactly as before. The admin token is now the only control over who can read tailnet identity from this process: if the set of people holding it is wider than the set who may see your users' email addresses, set a narrower admin.auth.token or bind admin.listen to loopback.
* **admin:** with an empty admin.auth.token, the admin status page and its JSON APIs (/, /api/status.json, /api/cardinality.json, /api/config.json, /api/rdns/purge) now return HTTP 403 on any non-loopback admin.listen instead of serving unauthenticated. The default listen is the wildcard :9091, so a default deployment is affected. Set admin.auth.token (e.g. TS2OTEL_ADMIN__AUTH__TOKEN) or bind admin.listen to loopback. The process still starts, and /healthz and /readyz remain open on every bind, so container and Kubernetes probes are unaffected.
* **stream:** an enabled streaming receiver with an empty streaming.token on a non-loopback streaming.listen now refuses every request with HTTP 403 instead of accepting unauthenticated POSTs. Log ingestion stops until streaming.token is set (e.g. TS2OTEL_STREAMING__TOKEN) or the listener is moved to a loopback address. The default listen is the wildcard :8088, so a receiver previously running without a token is affected. A loud ERROR naming both remedies is logged at startup.
* **config:** a config with a polling flowlogs/auditlogs max_window that is positive and <= interval now fails startup validation instead of only warning.
* **nodemetrics:** two node_metrics static targets resolving to the same effective identity (same normalized URL and instance label) now fail config validation instead of being silently double-scraped.
* **stream:** a corrupt or partially undecodable stream batch is now rejected with a 4xx (sender retries) instead of being partially ingested and acknowledged 200. The valid-prefix salvage behaviour is removed.
* **helm:** Helm installs/upgrades with replicaCount != 1 now fail rendering instead of deploying multiple pollers.

### Features

* **aclpolicy:** compile and evaluate a tailnet policy against observed flows ([a0a986e](https://github.com/rknightion/tailscale2otel/commit/a0a986e55c9d0b80fbe7764e65cff65204480037)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **admin:** built-in network flow visualiser at /flows ([4427507](https://github.com/rknightion/tailscale2otel/commit/44275077d8f36f85e3a2069bbf17f0b277a856c6)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **admin:** emitted-throughput and collector-fleet trend charts ([a1c1fe9](https://github.com/rknightion/tailscale2otel/commit/a1c1fe973f44c8227d012bc41fc77beb0d6c40e9)), closes [#223](https://github.com/rknightion/tailscale2otel/issues/223)
* **admin:** enable admin server by default on :9091 ([730d467](https://github.com/rknightion/tailscale2otel/commit/730d4678b0cbc3910b8c20b13b8f939c0a380609))
* **admin:** identity views on /flows — tag matrix, split tags, identity on connections ([dd81b6b](https://github.com/rknightion/tailscale2otel/commit/dd81b6b8f7fc7ea73874c5ecdfeb46d3ba75a2cb)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **admin:** show identity in full on /flows, unfiltered by pii_filter ([b0616a9](https://github.com/rknightion/tailscale2otel/commit/b0616a9add64c95ed21c5185bb2b00c107828d7d)), closes [#241](https://github.com/rknightion/tailscale2otel/issues/241) [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **admin:** the path-quality section on /flows ([6037e1c](https://github.com/rknightion/tailscale2otel/commit/6037e1cd914c0257bf88fb5de1c5df9a781db395)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **admin:** the policy section on /flows ([51937e3](https://github.com/rknightion/tailscale2otel/commit/51937e31dc2322a1d4f6f8c71a1b9a23a142d1fc)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **app:** add read-only cardinality and config JSON export endpoints ([30d0672](https://github.com/rknightion/tailscale2otel/commit/30d0672131576cbcff6db80d9da34488d2781458))
* **app:** build cardinality suite, collector freshness and API auth panels ([372627f](https://github.com/rknightion/tailscale2otel/commit/372627f59c29cf9eabddf08a9d7de54b0409f848))
* **app:** extend status DTO for cardinality suite, freshness and API auth ([71449f3](https://github.com/rknightion/tailscale2otel/commit/71449f346ffdd0c458c8167957437fa45a17da4d))
* **app:** feed the ACL evaluator from the acl and users collectors ([5587695](https://github.com/rknightion/tailscale2otel/commit/5587695b8c240b1ba878f0338442bf6f391265cd)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **app:** retain per-metric active-series history for cardinality growth view ([d072aac](https://github.com/rknightion/tailscale2otel/commit/d072aaccfa50a69629ebaf6c86281d0a48b1bd89))
* **collector:** track last successful run time for status freshness ([13f60e4](https://github.com/rknightion/tailscale2otel/commit/13f60e420111802a9a7404300401fbb6c29a0607))
* **config:** add cardinality warning/critical thresholds and label-value sample cap ([00b0a65](https://github.com/rknightion/tailscale2otel/commit/00b0a65d116f42f685fd623d198bf71309dc4523))
* **config:** reject positive max_window &lt;= interval for polling log collectors ([376b47d](https://github.com/rknightion/tailscale2otel/commit/376b47dbeaf0374331005f98475625a964a5ff70)), closes [#202](https://github.com/rknightion/tailscale2otel/issues/202)
* **console:** configurable status-page refresh interval (default 5s) ([9b13a84](https://github.com/rknightion/tailscale2otel/commit/9b13a845d610ef82ebc23918d4c1d06bacc788c4)), closes [#215](https://github.com/rknightion/tailscale2otel/issues/215)
* **deploy:** expose cardinality threshold + label-cap knobs in Helm chart ([5991d21](https://github.com/rknightion/tailscale2otel/commit/5991d21195ace8cb0a554728e208f8c02778d882)), closes [#208](https://github.com/rknightion/tailscale2otel/issues/208)
* **flowlog:** carry path, DERP region and identity on the rollup families ([cb73daa](https://github.com/rknightion/tailscale2otel/commit/cb73daa74969e32619129d029bbb8cf8160d34ed)), closes [#243](https://github.com/rknightion/tailscale2otel/issues/243)
* **flowlog:** decode embedded node identity for self-enrichment ([8cb3f7b](https://github.com/rknightion/tailscale2otel/commit/8cb3f7b17e5d38c43c7377c26686363e47bff1d0)), closes [#235](https://github.com/rknightion/tailscale2otel/issues/235)
* **flowlog:** name IP protocol 99 tsmp and explain what a TSMP flow means ([0971527](https://github.com/rknightion/tailscale2otel/commit/097152733415cc2a9a90cf7cb4dc73235acbd16a)), closes [#249](https://github.com/rknightion/tailscale2otel/issues/249)
* **flowlog:** reconcile each connection against the tailnet policy ([c114f92](https://github.com/rknightion/tailscale2otel/commit/c114f9250d9df062b99ca6a029494dfc61e5d818)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **flowlogs:** read the S3 export as a third ingestion source ([a8ce1aa](https://github.com/rknightion/tailscale2otel/commit/a8ce1aaa91bd5d424a139e7e2f8cb86428f61d23)), closes [#238](https://github.com/rknightion/tailscale2otel/issues/238)
* **flowstore:** aggregate the policy verdict, unexplained relationships and rule use ([ce15572](https://github.com/rknightion/tailscale2otel/commit/ce155721e2d155ee5f09ce1c8ae68936e44d6fa3)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **flowstore:** bounded in-memory store of recent flow activity ([cb40c29](https://github.com/rknightion/tailscale2otel/commit/cb40c293beb1cfc4a44702406501913557807d4b)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **flowstore:** classify how each peer was actually reached on the wire ([08d1724](https://github.com/rknightion/tailscale2otel/commit/08d17247650fddb74a45e774736d4462f2367ae1)), closes [#237](https://github.com/rknightion/tailscale2otel/issues/237)
* **pyroscope:** collect all profile types by default incl. goroutine-leak ([fec8915](https://github.com/rknightion/tailscale2otel/commit/fec891504e081d32919b5adc935a637dbe0f7e9f)), closes [#185](https://github.com/rknightion/tailscale2otel/issues/185)
* **stream:** make HEC batch delivery atomic instead of ACKing partial loss ([cfa330a](https://github.com/rknightion/tailscale2otel/commit/cfa330a33d2959e101a02ae0f2342a72e8c729eb)), closes [#201](https://github.com/rknightion/tailscale2otel/issues/201)
* **telemetry:** capture bounded per-label distinct values and plumb the cap from config ([c301413](https://github.com/rknightion/tailscale2otel/commit/c301413e5e7cbccfd4cb34c741555aae303708aa))
* **ui:** tabbed layout, light/dark theme, real charts, cardinality suite ([55cc1e6](https://github.com/rknightion/tailscale2otel/commit/55cc1e6b41886046d1291e31b9570528fafe37f8)), closes [#208](https://github.com/rknightion/tailscale2otel/issues/208)


### Bug Fixes

* **admin:** record the fail-closed status page as a breaking change ([5656149](https://github.com/rknightion/tailscale2otel/commit/5656149cbe863c3def450155d85b8fb3dfb4abca))
* **admin:** refuse the status page on a network-reachable bind with no token ([effb816](https://github.com/rknightion/tailscale2otel/commit/effb816987ef9bb06f297c66aec350166f9c66a2)), closes [#227](https://github.com/rknightion/tailscale2otel/issues/227)
* **alerts:** page on tagged device key expiry only, not untagged user devices ([15bf0ba](https://github.com/rknightion/tailscale2otel/commit/15bf0bafc80d8af90cb585e5cfbd3a89abb4d18c)), closes [#250](https://github.com/rknightion/tailscale2otel/issues/250)
* **api:** bound successful JSON responses before decoding ([054ee09](https://github.com/rknightion/tailscale2otel/commit/054ee098720073a93037d3b0debc06556b0a8cca)), closes [#210](https://github.com/rknightion/tailscale2otel/issues/210) [#211](https://github.com/rknightion/tailscale2otel/issues/211)
* **deps:** update github.com/tailscale/hujson digest to 10d7940 ([#213](https://github.com/rknightion/tailscale2otel/issues/213)) ([2a278df](https://github.com/rknightion/tailscale2otel/commit/2a278dfb1b325f1bb94dfe324718491ffb4a7972))
* **deps:** update github.com/tailscale/hujson digest to 78b5b16 ([#225](https://github.com/rknightion/tailscale2otel/issues/225)) ([e38676c](https://github.com/rknightion/tailscale2otel/commit/e38676cb3fdb7f6f9d40a3d8404c4cc0f1c317c4))
* **deps:** update module github.com/klauspost/compress to v1.19.1 ([#216](https://github.com/rknightion/tailscale2otel/issues/216)) ([c8fe2f4](https://github.com/rknightion/tailscale2otel/commit/c8fe2f42d15f126787e5a9e7e00f0720190e26de))
* **deps:** update module github.com/prometheus/client_golang to v1.24.0 ([#217](https://github.com/rknightion/tailscale2otel/issues/217)) ([a22617a](https://github.com/rknightion/tailscale2otel/commit/a22617ab613de83060ce2beb0c65a0a5f3eb6400))
* **deps:** update module github.com/prometheus/client_golang to v1.24.1 ([#247](https://github.com/rknightion/tailscale2otel/issues/247)) ([10c5e01](https://github.com/rknightion/tailscale2otel/commit/10c5e01567798f67e17d5d264480539c4e760118))
* **deps:** update module github.com/rknightion/tailscale2otel/v2 to v2.0.2 ([#188](https://github.com/rknightion/tailscale2otel/issues/188)) ([9325849](https://github.com/rknightion/tailscale2otel/commit/9325849e8b1fceaadc2f07648b9aed878d3073eb))
* **deps:** update module google.golang.org/grpc to v1.82.1 ([#192](https://github.com/rknightion/tailscale2otel/issues/192)) ([6d9c74d](https://github.com/rknightion/tailscale2otel/commit/6d9c74d42ebfc8431269c904fe7b08bcc133829d))
* **flowlog:** omit absent flow endpoints instead of fabricating them ([b6629a2](https://github.com/rknightion/tailscale2otel/commit/b6629a28704d43711c906a038a575fd2ad9e12c3)), closes [#236](https://github.com/rknightion/tailscale2otel/issues/236)
* **flowlog:** read Tailscale's ":0" as the absent port it is ([7d36026](https://github.com/rknightion/tailscale2otel/commit/7d360263a6d161e2f0467693bb4eed8181d5d4a8)), closes [#248](https://github.com/rknightion/tailscale2otel/issues/248)
* **flowlog:** stop naming the DERP relay marker as a destination ([2004791](https://github.com/rknightion/tailscale2otel/commit/20047914c5fabcee0ed47ea43700c3e501d3e789)), closes [#245](https://github.com/rknightion/tailscale2otel/issues/245)
* **flowlog:** timestamp flow logs by window start, not capture time ([a0cce89](https://github.com/rknightion/tailscale2otel/commit/a0cce89d313f82ed43a1e7ba8233ff2c5e3609a7)), closes [#234](https://github.com/rknightion/tailscale2otel/issues/234)
* **flowstore:** keep underlay ports out of the destination-services table ([e8156bf](https://github.com/rknightion/tailscale2otel/commit/e8156bf0cf9638030b5e3f29732f405016c16857)), closes [#246](https://github.com/rknightion/tailscale2otel/issues/246)
* **helm:** re-sync the chart config block with the app's config surface ([c817573](https://github.com/rknightion/tailscale2otel/commit/c817573ab84a29f370972d6d151b10894b93e184)), closes [#242](https://github.com/rknightion/tailscale2otel/issues/242)
* **helm:** reject any replicaCount other than 1 ([93cb2d5](https://github.com/rknightion/tailscale2otel/commit/93cb2d58d01f3c1812eb7ef82aefe1ae86e6150d)), closes [#203](https://github.com/rknightion/tailscale2otel/issues/203)
* **nodemetrics:** key delta baselines by source series, not post-drop labels ([b3217f6](https://github.com/rknightion/tailscale2otel/commit/b3217f68c36169f69ac2180a46461d17d76807b5)), closes [#199](https://github.com/rknightion/tailscale2otel/issues/199)
* **pii:** classify host:port IP values before falling back to hostnames ([a206df4](https://github.com/rknightion/tailscale2otel/commit/a206df4ad9d6af4203011955170b92b35e7d1dee)), closes [#198](https://github.com/rknightion/tailscale2otel/issues/198)
* **stream:** bound record count, unwrap depth and concurrent bodies; fail closed without a token ([992d7f6](https://github.com/rknightion/tailscale2otel/commit/992d7f6a0573b87940d435fb1c5cfaf89887f626)), closes [#209](https://github.com/rknightion/tailscale2otel/issues/209) [#228](https://github.com/rknightion/tailscale2otel/issues/228) [#229](https://github.com/rknightion/tailscale2otel/issues/229)
* **stream:** derive the listener write window from the process deadline ([f8dab4b](https://github.com/rknightion/tailscale2otel/commit/f8dab4bda1ab6e6eea5082d2d6a3984cb0fda3ba)), closes [#232](https://github.com/rknightion/tailscale2otel/issues/232)
* **stream:** record fail-closed receiver auth as a breaking change ([cd90397](https://github.com/rknightion/tailscale2otel/commit/cd9039748f9a3c24719659346db9b097dc349172))
* **telemetry:** apply the PII filter to span attributes ([0550813](https://github.com/rknightion/tailscale2otel/commit/05508138a17d3b0fdd85395ba1e2bc75ecc19566)), closes [#212](https://github.com/rknightion/tailscale2otel/issues/212)
* **telemetry:** drop service.version from the metrics resource ([#187](https://github.com/rknightion/tailscale2otel/issues/187)) ([1658133](https://github.com/rknightion/tailscale2otel/commit/1658133eb90c4089920aec195f4c20e9dfc85309))
* **telemetry:** give telemetry pipelines independent shutdown budgets ([c7f4f1e](https://github.com/rknightion/tailscale2otel/commit/c7f4f1e6262e50ffc48efc661e54426dd755975e)), closes [#204](https://github.com/rknightion/tailscale2otel/issues/204)
* **telemetry:** redact PII from log bodies, not only attributes ([5441abf](https://github.com/rknightion/tailscale2otel/commit/5441abf0d349955e51627cffd51bb226772d7887)), closes [#197](https://github.com/rknightion/tailscale2otel/issues/197)
* **tsapi:** bound OAuth/workload-identity token fetches through the body read ([4d5afa1](https://github.com/rknightion/tailscale2otel/commit/4d5afa1a7ce3b6c0718829c4ce0cb62d87d363c3)), closes [#200](https://github.com/rknightion/tailscale2otel/issues/200)
* **tsapi:** cap Retry-After backoff at the configured max_delay ([d581993](https://github.com/rknightion/tailscale2otel/commit/d5819931c9ca9a352b0f3ad98038aed2ac3ae7d2)), closes [#206](https://github.com/rknightion/tailscale2otel/issues/206)
* **webhook:** reject signed timestamps too far in the future ([94774c7](https://github.com/rknightion/tailscale2otel/commit/94774c755abfac6d879d3c39cef1f6800407cf67)), closes [#205](https://github.com/rknightion/tailscale2otel/issues/205)


### Build System

* move the module path to /v3 and guard the next major ([1739277](https://github.com/rknightion/tailscale2otel/commit/17392772d79ead14e5b5906a6197aafb4668a071)), closes [#244](https://github.com/rknightion/tailscale2otel/issues/244)

## [2.0.2](https://github.com/rknightion/tailscale2otel/compare/v2.0.1...v2.0.2) (2026-07-14)


### Bug Fixes

* **deps:** update module github.com/rknightion/tailscale2otel/v2 to v2.0.1 ([#177](https://github.com/rknightion/tailscale2otel/issues/177)) ([ac0e152](https://github.com/rknightion/tailscale2otel/commit/ac0e152218c392e9a7316adaa2c793830219ff09))

## [2.0.1](https://github.com/rknightion/tailscale2otel/compare/v2.0.0...v2.0.1) (2026-07-13)


### Bug Fixes

* **build:** bump module path to /v2 so v2.x releases can build ([c252d50](https://github.com/rknightion/tailscale2otel/commit/c252d5031eb83429000a5f7fb314394b8a6afb7a)), closes [#174](https://github.com/rknightion/tailscale2otel/issues/174)

## [2.0.0](https://github.com/rknightion/tailscale2otel/compare/v1.0.0...v2.0.0) (2026-07-13)


### ⚠ BREAKING CHANGES

* the telemetry attributes above (and their Prometheus label normalizations) are renamed with no compatibility window; update external queries per the docs/upgrading.md v2.0.0 table.

### Features

* add -version and -validate flags to the release binary ([86c2e35](https://github.com/rknightion/tailscale2otel/commit/86c2e35ec1667ac2588ff0037bf7e8730744afce)), closes [#162](https://github.com/rknightion/tailscale2otel/issues/162)
* align telemetry attributes with OTel semantic conventions ([e59642d](https://github.com/rknightion/tailscale2otel/commit/e59642d49d278ae49e422218b04586f4124b9093)), closes [#161](https://github.com/rknightion/tailscale2otel/issues/161)
* **auth:** workload identity federation (auth.method: workload_identity) ([d55341a](https://github.com/rknightion/tailscale2otel/commit/d55341aaa482ec43d05bedeab39e98d49f74e451)), closes [#168](https://github.com/rknightion/tailscale2otel/issues/168)
* **ci:** report which live-contract ops actually ran ([550f84d](https://github.com/rknightion/tailscale2otel/commit/550f84d5023bf9d5f75235d9981c43ef82b7c0a8))
* **collector:** OAuth Apps collector + OpenAPI spec re-vendor ([8f2c3ca](https://github.com/rknightion/tailscale2otel/commit/8f2c3cacdd1c7b9da833c5d01ee9609363b740f1)), closes [#167](https://github.com/rknightion/tailscale2otel/issues/167)
* **config:** file-based secrets (*_file) for all credentials ([a474fb9](https://github.com/rknightion/tailscale2otel/commit/a474fb95dad7b884b878955ea84f5894a4f45c51)), closes [#169](https://github.com/rknightion/tailscale2otel/issues/169)
* **deploy:** alert + dashboard pack for the v2.0.0 program ([25aa62b](https://github.com/rknightion/tailscale2otel/commit/25aa62bb55dad0056e132f1222d56fe97fd9bb3e)), closes [#172](https://github.com/rknightion/tailscale2otel/issues/172)
* **devices:** emit multipleConnections, blocksIncomingConnections, postureIdentity.disabled ([e5551fc](https://github.com/rknightion/tailscale2otel/commit/e5551fce3112477ce0be5d5529f6f1fd53b1a45d)), closes [#163](https://github.com/rknightion/tailscale2otel/issues/163)
* **devices:** posture-attribute expiry telemetry ([de0c50c](https://github.com/rknightion/tailscale2otel/commit/de0c50c31458639053d1f5db280d139b40a96462)), closes [#164](https://github.com/rknightion/tailscale2otel/issues/164)
* **keys:** key owner (userId) and auto-applied device tags ([e548e5e](https://github.com/rknightion/tailscale2otel/commit/e548e5e54d7f66b74c30d7ab1226ecdd3baa1398)), closes [#165](https://github.com/rknightion/tailscale2otel/issues/165)
* **nodemetrics:** curate key tailscaled client metrics into the named catalog ([c362a92](https://github.com/rknightion/tailscale2otel/commit/c362a9258ae09bc14189a5824fea99ae97cf4bad)), closes [#171](https://github.com/rknightion/tailscale2otel/issues/171)
* **security:** fuzz the untrusted-input decoders, add a vuln-reporting policy ([ba82856](https://github.com/rknightion/tailscale2otel/commit/ba8285649315baae6979ae36ea40799b885bd167)), closes [#144](https://github.com/rknightion/tailscale2otel/issues/144)
* **services:** resolve service-VIP flow peers to service names ([f3669cd](https://github.com/rknightion/tailscale2otel/commit/f3669cd544024498a2a31f8d68884fb0dbd9a8ae)), closes [#166](https://github.com/rknightion/tailscale2otel/issues/166)
* TLS support for the admin and Prometheus listeners ([63c02a1](https://github.com/rknightion/tailscale2otel/commit/63c02a183ff623aa6b09b4dadba1b94e9a0359c5)), closes [#170](https://github.com/rknightion/tailscale2otel/issues/170)


### Bug Fixes

* **ci:** don't fail fuzz jobs on Go's benign -fuzztime shutdown race ([c42b28d](https://github.com/rknightion/tailscale2otel/commit/c42b28d0223fd6bdc56b6e06af346ee3dd7bcb7c))
* **ci:** run the live API contract lane on ubuntu-latest ([0acd799](https://github.com/rknightion/tailscale2otel/commit/0acd799a430d713b3583578657cbdfecd62d5498)), closes [#160](https://github.com/rknightion/tailscale2otel/issues/160)
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.1 ([#142](https://github.com/rknightion/tailscale2otel/issues/142)) ([b7f83df](https://github.com/rknightion/tailscale2otel/commit/b7f83df71d69cae3b1b361538cc3527e007bbd58))
* **deps:** update module github.com/klauspost/compress to v1.19.0 ([#41](https://github.com/rknightion/tailscale2otel/issues/41)) ([15a754d](https://github.com/rknightion/tailscale2otel/commit/15a754d1f809bec9e5f01ad3e20df9289bb999ab))
* **deps:** update module google.golang.org/grpc to v1.82.0 ([#42](https://github.com/rknightion/tailscale2otel/issues/42)) ([8abf4ce](https://github.com/rknightion/tailscale2otel/commit/8abf4ce9c9fd1124a9ab7ef958c894365a85e7f1))
* **renovate:** stop raising invalid major bumps of tools/* indirect deps ([688a7a6](https://github.com/rknightion/tailscale2otel/commit/688a7a6271fe3afe146e6325c53ab395571b4a2f))

## [1.0.0](https://github.com/rknightion/tailscale2otel/compare/v0.6.0...v1.0.0) (2026-07-05)


### ⚠ BREAKING CHANGES

* v1.0.0 stabilises the public interface (config, metric names, HTTP endpoints, Helm values). There are no new breaking changes over 0.6.0; docs/upgrading.md carries the consolidated pre-1.0 to v1.0.0 migration notes for anyone upgrading from an earlier 0.x.

### Features

* declare stable v1.0.0 release ([eba5996](https://github.com/rknightion/tailscale2otel/commit/eba5996d51ff0013557ba450defa0257cea2f158))

## [0.6.0](https://github.com/rknightion/tailscale2otel/compare/v0.5.0...v0.6.0) (2026-07-04)


### Features

* **app,config:** readiness, cache reuse, User-Agent, rate-limit visibility, secret headers + collector fixes ([5d43509](https://github.com/rknightion/tailscale2otel/commit/5d4350941fb20ebbd2b9e271c12a4eb91b6cd63f)), closes [#66](https://github.com/rknightion/tailscale2otel/issues/66) [#76](https://github.com/rknightion/tailscale2otel/issues/76) [#57](https://github.com/rknightion/tailscale2otel/issues/57) [#85](https://github.com/rknightion/tailscale2otel/issues/85) [#70](https://github.com/rknightion/tailscale2otel/issues/70) [#79](https://github.com/rknightion/tailscale2otel/issues/79) [#73](https://github.com/rknightion/tailscale2otel/issues/73) [#61](https://github.com/rknightion/tailscale2otel/issues/61) [#63](https://github.com/rknightion/tailscale2otel/issues/63) [#67](https://github.com/rknightion/tailscale2otel/issues/67)
* **deploy:** add fsGroup, extra volumes/mounts, and baseline alert rules ([250b4c5](https://github.com/rknightion/tailscale2otel/commit/250b4c577bd3bf46c109c7d443b5b11eadf860cc)), closes [#82](https://github.com/rknightion/tailscale2otel/issues/82) [#83](https://github.com/rknightion/tailscale2otel/issues/83) [#123](https://github.com/rknightion/tailscale2otel/issues/123)
* **docs:** align docs site with m7kni.io brand + server-side SEO/LLM metadata ([77e7c4f](https://github.com/rknightion/tailscale2otel/commit/77e7c4f99f916b9bcc531af835726d2d6e1ce31f)), closes [#46](https://github.com/rknightion/tailscale2otel/issues/46)
* **helm:** add conditional liveness/readiness probes to deployment ([3210c9b](https://github.com/rknightion/tailscale2otel/commit/3210c9b6e320d01101831907969fce007822e686))
* **telemetry:** add GaugeSnapshot observable-gauge facade for churn-safe per-entity gauges ([ac22409](https://github.com/rknightion/tailscale2otel/commit/ac224092370efb8ff90840249727e7b5fb0164fb)), closes [#55](https://github.com/rknightion/tailscale2otel/issues/55)


### Bug Fixes

* **app:** emit enrich.cache_age at export time so staleness is detectable ([e3ef49e](https://github.com/rknightion/tailscale2otel/commit/e3ef49e5cc5f5b1ab8d2d9135aa7f2f54f2cb946)), closes [#108](https://github.com/rknightion/tailscale2otel/issues/108)
* **app:** join receivers before shutdown; attribute tailnet client failures; static node_metrics once ([f0e20d1](https://github.com/rknightion/tailscale2otel/commit/f0e20d116a4f2ce6daa07d192eabdf10b75c060e)), closes [#53](https://github.com/rknightion/tailscale2otel/issues/53) [#125](https://github.com/rknightion/tailscale2otel/issues/125) [#59](https://github.com/rknightion/tailscale2otel/issues/59)
* **app:** report dedup self-obs for every tailnet runtime, not just runtimes[0] ([eb2700d](https://github.com/rknightion/tailscale2otel/commit/eb2700d619212badec2eda143921f337e697b385)), closes [#60](https://github.com/rknightion/tailscale2otel/issues/60)
* **app:** status page reads per-tailnet identity in multi-tailnet (list) mode ([796c75b](https://github.com/rknightion/tailscale2otel/commit/796c75b442438bc79aca3ec9ab4956526785aca2)), closes [#116](https://github.com/rknightion/tailscale2otel/issues/116)
* **app:** stop double-counting self-obs under provider=headscale ([543b336](https://github.com/rknightion/tailscale2otel/commit/543b336414a376f58d76234a797f61b45e2045cb)), closes [#54](https://github.com/rknightion/tailscale2otel/issues/54)
* **auditlogs:** include action/target in the grouped boundary-dedup key ([47f0eb1](https://github.com/rknightion/tailscale2otel/commit/47f0eb1c207bb9392206678df4a0ffea4c35945e)), closes [#97](https://github.com/rknightion/tailscale2otel/issues/97)
* **collector:** checkpoint resilience + effective-store reporting + compile-time registry check ([38dfcaa](https://github.com/rknightion/tailscale2otel/commit/38dfcaa9e73f9d8ecd1b585c236f54831993cb68)), closes [#69](https://github.com/rknightion/tailscale2otel/issues/69) [#105](https://github.com/rknightion/tailscale2otel/issues/105) [#58](https://github.com/rknightion/tailscale2otel/issues/58)
* **collector:** don't count shutdown cancellation as a collector scrape failure ([0dc5ec0](https://github.com/rknightion/tailscale2otel/commit/0dc5ec00063cd568b4e78bb4aa4efa7d9f2cb6a0)), closes [#93](https://github.com/rknightion/tailscale2otel/issues/93)
* **collector:** errors.As 403 classification (flowlogs) + Headscale adapter fidelity ([3b4cbbb](https://github.com/rknightion/tailscale2otel/commit/3b4cbbbb44b9cbfd265bef1b864e7724ef1bc8b5)), closes [#95](https://github.com/rknightion/tailscale2otel/issues/95) [#64](https://github.com/rknightion/tailscale2otel/issues/64)
* **collector:** posture-log PII routing, posture status.error signal, device tags on status page ([6035361](https://github.com/rknightion/tailscale2otel/commit/603536148b40dce87fb99eff53143401bf224dfd)), closes [#56](https://github.com/rknightion/tailscale2otel/issues/56) [#99](https://github.com/rknightion/tailscale2otel/issues/99) [#102](https://github.com/rknightion/tailscale2otel/issues/102)
* **collectors:** migrate churning per-entity gauges to observable snapshots (fixes ghost series) ([479575e](https://github.com/rknightion/tailscale2otel/commit/479575e1894dcd4809012f093154e8f7a79fb6bb)), closes [#55](https://github.com/rknightion/tailscale2otel/issues/55)
* **config:** close validation gaps + backfill tailnet HTTP defaults ([4781a88](https://github.com/rknightion/tailscale2otel/commit/4781a88b2e662f5a94bf82a9a5b1758157cb77ed)), closes [#52](https://github.com/rknightion/tailscale2otel/issues/52) [#104](https://github.com/rknightion/tailscale2otel/issues/104) [#106](https://github.com/rknightion/tailscale2otel/issues/106)
* **config:** headscale receiver guard/warnings + least-privilege tailnet OAuth scopes ([45d73b8](https://github.com/rknightion/tailscale2otel/commit/45d73b81d22adafafa97b8bcfe0914bce0732ae3)), closes [#117](https://github.com/rknightion/tailscale2otel/issues/117) [#127](https://github.com/rknightion/tailscale2otel/issues/127)
* **config:** validate receiver paths, grpc endpoint shape, required tailnet; align Helm defaults ([030b185](https://github.com/rknightion/tailscale2otel/commit/030b185cb08c10a46e97066bae62ce108ea5e07f))
* **deploy:** correct broken PromQL in shipped alerts + flagship dashboard ([08d0b87](https://github.com/rknightion/tailscale2otel/commit/08d0b87db939eec4fb23b87ccc0f5762abeb0a59)), closes [#107](https://github.com/rknightion/tailscale2otel/issues/107) [#109](https://github.com/rknightion/tailscale2otel/issues/109) [#110](https://github.com/rknightion/tailscale2otel/issues/110) [#111](https://github.com/rknightion/tailscale2otel/issues/111)
* **deps:** update module github.com/grafana/pyroscope-go to v1.4.0 ([#45](https://github.com/rknightion/tailscale2otel/issues/45)) ([be6e1d9](https://github.com/rknightion/tailscale2otel/commit/be6e1d98cbbcdcf89ca2fd9976d6c79ab6f1a141))
* **ingestion:** bound wire-derived metric attribute values (audit action/origin, flow proto) ([742e6c1](https://github.com/rknightion/tailscale2otel/commit/742e6c1d4713fca71956b1ca97325d46354203f1)), closes [#77](https://github.com/rknightion/tailscale2otel/issues/77)
* **nodemetrics:** bound per-tick scrape time (worker pool + interval deadline) ([ff47ce3](https://github.com/rknightion/tailscale2otel/commit/ff47ce33dd2b01aa890cc56d0560ed6d2a815b0a)), closes [#80](https://github.com/rknightion/tailscale2otel/issues/80)
* **nodemetrics:** stable, batch-independent instance-label disambiguation ([403dd98](https://github.com/rknightion/tailscale2otel/commit/403dd9842f5fde543ed217255a1d5a5be75462ca)), closes [#98](https://github.com/rknightion/tailscale2otel/issues/98)
* **pii:** register user identity keys so per-user gauges suppress instead of collapsing ([7126f31](https://github.com/rknightion/tailscale2otel/commit/7126f3177fa09c5d2ad28947e9567be5c18510c5)), closes [#74](https://github.com/rknightion/tailscale2otel/issues/74)
* **rdns:** enforce cache bound under concurrency + fix Close()/LookupName WaitGroup race ([ec63303](https://github.com/rknightion/tailscale2otel/commit/ec63303f0a2c4ac6556475cc05e8490b94bbc9a9)), closes [#118](https://github.com/rknightion/tailscale2otel/issues/118) [#121](https://github.com/rknightion/tailscale2otel/issues/121)
* **rdns:** pick PTR name deterministically to stop flow-metric label flap ([158b29f](https://github.com/rknightion/tailscale2otel/commit/158b29fe65e18d0905204b42bdadc9557154e405)), closes [#119](https://github.com/rknightion/tailscale2otel/issues/119)
* **security/telemetry:** OTLP skip-verify knob, scrub lab identifiers, correct stale comments/descriptions ([33942fe](https://github.com/rknightion/tailscale2otel/commit/33942fe46cfcf51a112a4c5b0041a59c0ffd97a3)), closes [#94](https://github.com/rknightion/tailscale2otel/issues/94) [#89](https://github.com/rknightion/tailscale2otel/issues/89) [#51](https://github.com/rknightion/tailscale2otel/issues/51) [#65](https://github.com/rknightion/tailscale2otel/issues/65) [#68](https://github.com/rknightion/tailscale2otel/issues/68)
* **stream:** salvage the valid decoded prefix from a corrupted HEC batch ([829c09a](https://github.com/rknightion/tailscale2otel/commit/829c09a4ae0fbf8b036c5c1c53d68002933abb88)), closes [#96](https://github.com/rknightion/tailscale2otel/issues/96)
* **telemetry:** stop /metrics 500 on tailnet_name=false; classify instrument-name errors; guard const-attr collisions ([16246da](https://github.com/rknightion/tailscale2otel/commit/16246dab808c167546c384a8f941397cc5e3ce66)), closes [#103](https://github.com/rknightion/tailscale2otel/issues/103) [#91](https://github.com/rknightion/tailscale2otel/issues/91) [#62](https://github.com/rknightion/tailscale2otel/issues/62)
* **tsapi:** bound the OAuth token fetch so a hung refresh can't stall collectors forever ([086c9b5](https://github.com/rknightion/tailscale2otel/commit/086c9b5d383bcacb9e2a2251e49e4d671fc132ee)), closes [#84](https://github.com/rknightion/tailscale2otel/issues/84)
* **tsapi:** tolerate empty device timestamps; fix ServiceHost stableNodeID tag ([bb4d575](https://github.com/rknightion/tailscale2otel/commit/bb4d57534313a58915fecf4bd70f5d8cdfb64a1b)), closes [#48](https://github.com/rknightion/tailscale2otel/issues/48) [#72](https://github.com/rknightion/tailscale2otel/issues/72)


### Performance

* **telemetry:** alloc-free label-collision fast path; harden portservice gen; document Headscale ([4984ad6](https://github.com/rknightion/tailscale2otel/commit/4984ad6ea8cc16e67aa5f49b5c548f56530d5da4)), closes [#86](https://github.com/rknightion/tailscale2otel/issues/86) [#128](https://github.com/rknightion/tailscale2otel/issues/128) [#71](https://github.com/rknightion/tailscale2otel/issues/71)

## [0.5.0](https://github.com/rknightion/tailscale2otel/compare/v0.4.0...v0.5.0) (2026-06-26)


### Features

* **app:** auto-resolve tailnet name from the "-" placeholder ([f660faa](https://github.com/rknightion/tailscale2otel/commit/f660faa0292db3f60a5fa3c9055616d163a85599))
* **ci:** adversarial Tailscale API drift detection suite ([e1e5e20](https://github.com/rknightion/tailscale2otel/commit/e1e5e200d1e7c94e068c63e5a813d4f0c8998573))
* **metrics:** add opt-in Prometheus /metrics pull endpoint ([e63e4b0](https://github.com/rknightion/tailscale2otel/commit/e63e4b0473485202bbb90019948ca5777c77d63f))
* **telemetry:** emit tailnet/provider as signal attributes, off the Resource ([6cfbb52](https://github.com/rknightion/tailscale2otel/commit/6cfbb5272f8ac2b11b58444af0453f395dc83cf4))


### Bug Fixes

* **app:** hostname-free instance ID under pii_filter; validate and clamp OTLP metric interval ([81accad](https://github.com/rknightion/tailscale2otel/commit/81accad19f77c727d285c1814c70d96addf506d5))
* **audit:** bound audit-change metric labels; keep identifiers out of ACL/key log bodies ([21cd0f9](https://github.com/rknightion/tailscale2otel/commit/21cd0f9be73292fc51a131e03d3a9df282b4522c))
* **ci:** vendor OpenAPI spec to committed spec/ baseline (drift lanes need it in CI) ([4f5f665](https://github.com/rknightion/tailscale2otel/commit/4f5f6656437f2523a1cef3d23ef3ddae9bbeee06))
* **config:** redact Secret under JSON/YAML marshaling + permissions/cardinality advisories ([82d620d](https://github.com/rknightion/tailscale2otel/commit/82d620df25a2f55c9eac59a9c2723a0f463885d9))
* **grafana:** query tailnet/provider as direct labels, drop target_info joins ([78b80a0](https://github.com/rknightion/tailscale2otel/commit/78b80a0ba9315bbdda2940599aceeb5590ac09cd))
* **helm:** never render empty secret keys; serve multi-tailnet config from a Secret (chart 0.7.3) ([bffe3f1](https://github.com/rknightion/tailscale2otel/commit/bffe3f170b1cebde2fb1ad919dd7bda47dcd042b))
* **http:** bound request/response lifetimes on the admin and metrics servers ([f5a3340](https://github.com/rknightion/tailscale2otel/commit/f5a334050718fa2fa2e2cfaa5e5735a16e7584e4))
* **lint:** suppress SA5011 false-positive on t.Fatal nil-guards in tests ([15a3096](https://github.com/rknightion/tailscale2otel/commit/15a3096daf57e61563a560e9dd79edfd5325f197))
* **nodemetrics:** restrict discovery to Tailscale address ranges and cap delta baselines ([cc990fb](https://github.com/rknightion/tailscale2otel/commit/cc990fb6ab62f2b70b0a49f245162da6719a5ecf))
* **telemetry:** respect pii_filter.tailnet_name on universal const attrs; cap collision diagnostics ([79a35a7](https://github.com/rknightion/tailscale2otel/commit/79a35a71becef7a09c4d187fcf9ea06e55e312c3))
* **tsapi:** elide variable path segments from API endpoint labels ([91ef35a](https://github.com/rknightion/tailscale2otel/commit/91ef35a9a95d6526ee0894e7240753acd38a39fa))
* **tsapi:** keep OAuth token-endpoint response bodies out of traces and status ([d4276a5](https://github.com/rknightion/tailscale2otel/commit/d4276a5bbbdb169266042d928ac97adb3300f4e0))


### Performance

* **telemetry:** drop exemplar reservoirs for synchronous non-histogram instruments ([c31d7ba](https://github.com/rknightion/tailscale2otel/commit/c31d7bae4e4c160bf966a4b27f0898cd1c61d80c))

## [0.4.0](https://github.com/rknightion/tailscale2otel/compare/v0.3.0...v0.4.0) (2026-06-08)


### Features

* **app:** multi-tailnet/MSP via per-tailnet OTEL providers ([6648327](https://github.com/rknightion/tailscale2otel/commit/664832749621ce19f25a4dfb0f6fb0dcf54769bb))
* **pii:** configurable redaction filter + identifier backfill (J+K) ([8ed3ede](https://github.com/rknightion/tailscale2otel/commit/8ed3edea24f691e50a367251256d501e74a882b8))
* **provider:** add Headscale control-plane provider ([a5e48a4](https://github.com/rknightion/tailscale2otel/commit/a5e48a4a1da86f64f74cfc86070a536eac087acc))
* **telemetry:** OTLP export-duration self-observability histogram (C2) ([0ff4437](https://github.com/rknightion/tailscale2otel/commit/0ff4437602e80a62ea34224fcad8692c2e93ffa0))
* **viz:** drain dashboard/alert backlog — panels, PII rendering, multi-tailnet, taxonomy ([096ebec](https://github.com/rknightion/tailscale2otel/commit/096ebec576a03d870f0800a3fd038eb3e0934134))


### Refactoring

* **logs:** keep redactable PII identifiers out of log bodies ([dfe001a](https://github.com/rknightion/tailscale2otel/commit/dfe001a216c254ac04938f9dd656bfada36d3be7))

## [0.3.0](https://github.com/rknightion/tailscale2otel/compare/v0.2.0...v0.3.0) (2026-06-07)


### Features

* **acl:** policy risk-scoring gauges (wildcard/unrestricted/autoapprover/ssh/posture) ([de8100c](https://github.com/rknightion/tailscale2otel/commit/de8100cebbc89ea7c1024254f786b88a4704c29b))
* **audit:** curated security/lifecycle change counter + device churn ([98bcc48](https://github.com/rknightion/tailscale2otel/commit/98bcc4819be966e1699a07ffadb3792c4430f3f9))
* **collector:** per-collector scrape staleness + budget-headroom gauges ([f43fdd8](https://github.com/rknightion/tailscale2otel/commit/f43fdd84315130a28abc99a0fc1d9f637f920f2b))
* **devices,flowlogs:** connectivity quality + exit-node/subnet-router analytics (B3+B4) ([f58b73b](https://github.com/rknightion/tailscale2otel/commit/f58b73bc3ace0c3a45ad998a7475f1093cd8dfe5))
* **devices:** fleet hygiene roll-ups (untagged/ephemeral/version/tag distributions + key-expiry histogram) ([da158e3](https://github.com/rknightion/tailscale2otel/commit/da158e3a53eef66e1465997a23cc5eec0f292c12))
* **devices:** inventory outstanding device-share invites ([5bdfa85](https://github.com/rknightion/tailscale2otel/commit/5bdfa855b831af724d431b1dc048df52a62dbb03))
* **dns:** unified DNS configuration with override-local + per-resolver exit-node visibility ([b51b5dc](https://github.com/rknightion/tailscale2otel/commit/b51b5dcd62105d878763eb0d534f3a58b09a4ec3))
* **keys:** inventory OAuth clients & API tokens via the unified key model ([4a8a3f7](https://github.com/rknightion/tailscale2otel/commit/4a8a3f70a81e20f719d2fc7fbf7c2e196f7c0529))
* **selfobs:** API request latency histogram (api.duration) ([756b042](https://github.com/rknightion/tailscale2otel/commit/756b042b5d5ea879f2f4f2845c84b694b6990260))
* **selfobs:** ingestion volume + OTLP export-cost self-observability (C8) ([d517fa0](https://github.com/rknightion/tailscale2otel/commit/d517fa0d7dbc93b8014ad1eb020e78b3b2ddb539))
* **selfobs:** receiver in-flight/duration, dedup hits, checkpoint/process/config health (C6/C7/C9) ([e09ffcc](https://github.com/rknightion/tailscale2otel/commit/e09ffccd1c40dfc6f647dc1f30db5f112409712b))
* **telemetry:** cardinality headroom — series.limit + series.overflowing self-obs gauges ([be7be05](https://github.com/rknightion/tailscale2otel/commit/be7be052c1274eb4da990f4790c141db66d1e111))
* **telemetry:** OTEL traces pillar — scrape/API/receiver spans + exemplars ([e8b78ee](https://github.com/rknightion/tailscale2otel/commit/e8b78eebd5dc01bef5ce5a765be57b5f888294df))
* **version:** self update-available + device version-skew via shared release fetcher ([02a47d1](https://github.com/rknightion/tailscale2otel/commit/02a47d1fff96959a7f734cfa514e7bb5df1e2bfb))


### Bug Fixes

* **docs:** remove glightbox slide_effect option (rejected by zensical 0.0.44) ([5083835](https://github.com/rknightion/tailscale2otel/commit/50838350c1486e6b895ef2f880ea18a27ebba99c))
* **keys:** correct stale docs and keys-by-type dashboard aggregation ([b9420c9](https://github.com/rknightion/tailscale2otel/commit/b9420c971522eaf55f00318b721b80815e364dc3))
* **selfobs:** drop unnecessary int64 conversion in tvToSeconds (unconvert) ([012307f](https://github.com/rknightion/tailscale2otel/commit/012307fc72330320f32188ec2764a6ff41c22090))

## 0.2.0 (2026-06-06)


### ⚠ BREAKING CHANGES

* **config:** restructure schema, env-driven loader, generated env-var reference
* node-metrics series now carry the scraped node's identity on the `tailscale_node` label instead of `instance` (which on Grafana Cloud always held the collector host); update node-metrics dashboards/queries accordingly. The per-device posture log now defaults to on-change; set

### Features

* **admin:** add status landing page, JSON API endpoint, and opt-in profiling (pprof + Pyroscope) ([282a333](https://github.com/rknightion/tailscale2otel/commit/282a33341b5c31da979b7c5da098640e5c1593b4))
* **admin:** authenticate status page + pprof with a shared token ([bbfea01](https://github.com/rknightion/tailscale2otel/commit/bbfea01032c68cdb718df2baca5a45da55676c0f))
* **admin:** per-collector info tooltip on status page ([5bfd025](https://github.com/rknightion/tailscale2otel/commit/5bfd025087e4fdb6b60f2c9c1536b24545e324c7))
* **alerts:** add Grafana-managed alert + recording rules ([a49dab0](https://github.com/rknightion/tailscale2otel/commit/a49dab0b4f8ef58f4ea2aa07ba2637431cc8c60f))
* **app:** derive overall health + enrich collector status rows ([e3f86b8](https://github.com/rknightion/tailscale2otel/commit/e3f86b8ff3cf0867ed69b70f620bfa27fce99266))
* **app:** redesign admin status page — health, sparklines, API panel, live tables ([e7a26d5](https://github.com/rknightion/tailscale2otel/commit/e7a26d5b0c963ef0e97ee42bedf9789920bf7bc3))
* **app:** sample runtime/cardinality trends for status sparklines ([b03d4a1](https://github.com/rknightion/tailscale2otel/commit/b03d4a154adad17ad6565550ae944ca08a24f5ac))
* **app:** start the series.active cardinality reporter, gated by self-obs ([a9db840](https://github.com/rknightion/tailscale2otel/commit/a9db8407ea342e355841b3a39a19cda3244fcf28))
* **app:** surface per-endpoint API health and window checkpoint state ([66359f6](https://github.com/rknightion/tailscale2otel/commit/66359f602908d51ea1819d473c521df2c89e8b45))
* **app:** tag subsystem loggers with component for per-subsystem filtering ([da75818](https://github.com/rknightion/tailscale2otel/commit/da75818451d5c2887de8c02cb3c2b10fb4ee7f48))
* **app:** wire dynamic node-metrics discovery from the devices API ([3900f89](https://github.com/rknightion/tailscale2otel/commit/3900f893169a53cc0c6fc72b5745b344e7cbda5a))
* **app:** wire node-metrics passthrough filters into nodeMetricsOptions ([1c42f81](https://github.com/rknightion/tailscale2otel/commit/1c42f812ad5711d5bde7f627e256b61f6de5d3c3))
* bounded top-N flow-metric rollups (default) with __other__ + unique counts ([d8bcbb8](https://github.com/rknightion/tailscale2otel/commit/d8bcbb884d3dc0cce7e63892377f4d92f6e3dc68))
* cardinality cap, stream feature.enabled, posture metric, node-label fix ([d3e5494](https://github.com/rknightion/tailscale2otel/commit/d3e54949df97be0c084aaa728fb8cfd3c1397e17))
* **cardinality:** per-entity gauge toggles for devices/users/keys ([389352f](https://github.com/rknightion/tailscale2otel/commit/389352fccb416fcb8c6c725e6d1892b80f74721b))
* **collector:** track per-collector run history and consecutive failures ([4f7e5ca](https://github.com/rknightion/tailscale2otel/commit/4f7e5ca46f2d4531199ca73df4f152fcbedf9bd7))
* **config:** add node_metrics.discovery schema ([7b29868](https://github.com/rknightion/tailscale2otel/commit/7b2986889cc6e8abc4b4dc585ea7785549e9d574))
* **config:** document new collectors + cardinality toggles (config + Helm chart) ([fb55c8c](https://github.com/rknightion/tailscale2otel/commit/fb55c8cd1c2999f486804fd1f5b3313560fe2ffe))
* **config:** redact credential fields via a Secret type ([987de8f](https://github.com/rknightion/tailscale2otel/commit/987de8fa1f7202567858246e8447392b41da3454))
* **config:** restructure schema, env-driven loader, generated env-var reference ([0891d26](https://github.com/rknightion/tailscale2otel/commit/0891d26133881fb39f351c116d74e4a104b6fd67))
* **config:** warn on undefined ${ENV} references at load ([d10b3cb](https://github.com/rknightion/tailscale2otel/commit/d10b3cbba4f8d005e90555033ecf568dd5b945b3))
* **contacts:** add tailnet contact verification collector ([9ddbc66](https://github.com/rknightion/tailscale2otel/commit/9ddbc66ec9ca72d57606e92219be36e98e8765bd))
* **devices:** add tailnet-lock errors + per-DERP-region rollup ([dbbcd19](https://github.com/rknightion/tailscale2otel/commit/dbbcd19461a725328931a6ba0c77f0ce7ddcb1d3))
* **devices:** add tailscale.tags label to per-device gauges ([3c8c5d1](https://github.com/rknightion/tailscale2otel/commit/3c8c5d18ce55448d71185c66ef42b082e5765ade))
* **devices:** expose MDM/posture attributes as queryable metrics ([e3eb199](https://github.com/rknightion/tailscale2otel/commit/e3eb199a31a1182e92976feac5773a8689fce942))
* flow-log service-name mapping, independent port toggles, external reverse-DNS ([0835122](https://github.com/rknightion/tailscale2otel/commit/08351221c3d5e1f8aa42247ca0f7fc209330fa99))
* **grafana:** add Cardinality & Cost tab ([1a93a1e](https://github.com/rknightion/tailscale2otel/commit/1a93a1e455d3c84056dcef8384aa22667189d178))
* **grafana:** add comprehensive v2-schema multi-tab dashboard (generated) ([843f1e0](https://github.com/rknightion/tailscale2otel/commit/843f1e05140e58b769c6bd731c7ef1f7c5002845))
* **grafana:** add DERP-vs-direct connection-path row to Node Metrics tab ([0a47685](https://github.com/rknightion/tailscale2otel/commit/0a4768507419d56b2d3f0eb4dd90dc9498a55ad8))
* **grafana:** add Security & Audit tab ([027c9fb](https://github.com/rknightion/tailscale2otel/commit/027c9fb8cfe2c4d043226edc77a88387ef452671))
* **grafana:** add tag filter and Devices-by-tag panel to Fleet tab ([ce86f71](https://github.com/rknightion/tailscale2otel/commit/ce86f71f6239b00493032ae72c8d091f9cbff04b))
* **grafana:** dashboard coverage for new collectors (3131e672+) ([ec527f6](https://github.com/rknightion/tailscale2otel/commit/ec527f632e60e17ac89d45f83ee70eabe06b5fd1))
* **grafana:** surface alloc churn, heap objects, GC next-target in Diagnostics ([e4c52f1](https://github.com/rknightion/tailscale2otel/commit/e4c52f1a40eda10a3e7c2d11891a80d6d1352933))
* **helm:** expose collectors.devices.attribute_namespaces ([1dfa89e](https://github.com/rknightion/tailscale2otel/commit/1dfa89e6478e65e78b704e24ee3bf68b66fed6a9))
* **logstream:** add log-stream delivery-health collector ([a0b259b](https://github.com/rknightion/tailscale2otel/commit/a0b259bf77d0aa811293bf382dce12735ff55422))
* **nodemetrics:** add metric_allow/metric_deny/drop_labels passthrough filters ([603790c](https://github.com/rknightion/tailscale2otel/commit/603790c0ef8873ad7df77509b86604aa03546283))
* **nodemetrics:** emit discovery-health gauges ([cbb4831](https://github.com/rknightion/tailscale2otel/commit/cbb4831329c94a7d96e2f3d5fa98ad67dc00d632))
* **nodemetrics:** support dynamic target discovery ([1b86831](https://github.com/rknightion/tailscale2otel/commit/1b86831719463444c4cc492833c4665c34b380d8))
* **posture:** add device-posture integration sync-health collector ([3131e67](https://github.com/rknightion/tailscale2otel/commit/3131e6728ca81f8424d179f7157ad428f0cadbfe))
* **rdns:** observability, purge control, and larger defaults for the PTR cache ([a8b8867](https://github.com/rknightion/tailscale2otel/commit/a8b88677de64ae70a6ddd9f07ff68e82569363a5))
* **ringbuf:** add generic thread-safe bounded ring buffer ([14c01c7](https://github.com/rknightion/tailscale2otel/commit/14c01c7047ba44a9efe4ed3018e38fadec33498e))
* **selfobs:** add runtime, dedup, and component-error self-observability metrics ([b0fa95f](https://github.com/rknightion/tailscale2otel/commit/b0fa95f6de9a9c9d0fc267d024f8a6094235637e))
* **services:** add Tailscale Services (VIP) collector ([30900f4](https://github.com/rknightion/tailscale2otel/commit/30900f41a0222c7e1331be84db0674420dc9f005))
* **settings:** surface httpsEnabled, aclsExternallyManaged & external-tailnets role ([667e4e7](https://github.com/rknightion/tailscale2otel/commit/667e4e787c522e6994bb97ef9dcc3a81039e4148))
* **telemetry:** add tailscale2otel.series.active cardinality self-metric ([918ca76](https://github.com/rknightion/tailscale2otel/commit/918ca76e654348b2e9333fa3b4abd84a8a810b26))
* **tsapi:** add equal-jitter to retry backoff ([62f73ca](https://github.com/rknightion/tailscale2otel/commit/62f73cad8d719c16d87f71680936469278f017c3))
* **tsapi:** decode per-device tags from /devices?fields=all ([6e7906a](https://github.com/rknightion/tailscale2otel/commit/6e7906a24401a2cf4ce3fcf396823883ce007d54))
* **tsapi:** honor HTTP-date form of Retry-After ([8e0ce6e](https://github.com/rknightion/tailscale2otel/commit/8e0ce6e9af69fa3f0bfd6bedf2a1bb6618c02523))
* **tsapi:** per-attempt timeout so long Retry-After is honored ([85c3584](https://github.com/rknightion/tailscale2otel/commit/85c35846ae6304226d46dcd9ea7f2d26ecf51d6d))
* **tsapi:** rate-limit retries, not just first attempt ([87107a1](https://github.com/rknightion/tailscale2otel/commit/87107a1bb2b7608952bbcbd29bf957b54cbee863))
* **tsapi:** status-aware retry logging (429 INFO, 5xx DEBUG, 401 ERROR) ([65403c8](https://github.com/rknightion/tailscale2otel/commit/65403c83e69e5a5d11b94b89f39bd6f4d033f348))
* **tsapi:** widen request hook to RequestInfo (latency + error) ([4d89430](https://github.com/rknightion/tailscale2otel/commit/4d89430541effdd0b5ad0fc23f15ba44bec11779))
* **webhooks:** add webhook-endpoint inventory collector ([8931eb9](https://github.com/rknightion/tailscale2otel/commit/8931eb96dd7e823e532b16ec03283ee3e1612cbe))


### Bug Fixes

* **app:** don't log receiver clean shutdown as ERROR ([0db54c8](https://github.com/rknightion/tailscale2otel/commit/0db54c8a093239b713e63d5507c47721b0a07158))
* **ci:** authenticate cosign to ghcr.io before signing the chart ([c363142](https://github.com/rknightion/tailscale2otel/commit/c3631427cfebc9214b1ec15f9171d5a8cc03dda5))
* **ci:** bump Go to 1.26.4 to clear govulncheck stdlib findings ([5345bce](https://github.com/rknightion/tailscale2otel/commit/5345bcea1c809e38b5a7f508c1ebe7d363e97ce0))
* **ci:** bump tool modules to go 1.26.4 to match root module ([50cb7db](https://github.com/rknightion/tailscale2otel/commit/50cb7db6e0bd9d76419a560c0ddd22e58c01dcfe))
* **ci:** clear govulncheck stdlib findings + fix broken action versions ([62ace00](https://github.com/rknightion/tailscale2otel/commit/62ace0061a6e9b763e9b98c69e2cda33360168b7))
* **ci:** cosign snapshot image digest ([#12](https://github.com/rknightion/tailscale2otel/issues/12)) ([5bf2fa0](https://github.com/rknightion/tailscale2otel/commit/5bf2fa02f832e7b5cb80b9c466d565ddb74c24d4))
* **ci:** make snapshot chart prerelease version valid SemVer ([ba12049](https://github.com/rknightion/tailscale2otel/commit/ba12049863db3a10bdaa95e1ab2cdc2010734f36))
* **ci:** pin cosign installer action ([#10](https://github.com/rknightion/tailscale2otel/issues/10)) ([8ae03eb](https://github.com/rknightion/tailscale2otel/commit/8ae03ebb6a8012886016980a86d90e461bc0700a))
* **ci:** pin cosign-installer to [@v3](https://github.com/v3) (no moving v4 tag exists) ([37c9f7f](https://github.com/rknightion/tailscale2otel/commit/37c9f7ff414c1212b218a241b3fd070e7c7c01e8))
* **ci:** pin cosign-installer to [@v4](https://github.com/v4).1.2 (required for cosign v3+) ([0bf6156](https://github.com/rknightion/tailscale2otel/commit/0bf61560157e798cfb252841b2bb078bcf24bb17))
* **ci:** rename helm-values-schema-json input -&gt; values ([0a0b900](https://github.com/rknightion/tailscale2otel/commit/0a0b90098e5fb67b525a01f9dde62c285bcf140e))
* **ci:** use correct losisin/helm-docs-github-action@v2 repo ([2680758](https://github.com/rknightion/tailscale2otel/commit/26807585d24c8db31b917cc9d7a6852ff13c731b))
* **collector:** run first collector tick promptly at startup ([2c72ee3](https://github.com/rknightion/tailscale2otel/commit/2c72ee3296720cf0f9a5728c28d4c62c046da1c0))
* **config:** scope the undefined-${ENV} advisory to active config values ([d6809f8](https://github.com/rknightion/tailscale2otel/commit/d6809f8dc5491938b4e860089a18a50185cfb9e6))
* **deps:** update github.com/tailscale/hujson digest to ecc657c ([d9843a0](https://github.com/rknightion/tailscale2otel/commit/d9843a0c6eee1b5b02e2e23759ca48d3b32649b6))
* **docker:** copy per-platform binary in dockers_v2 multi-arch build ([f780ca5](https://github.com/rknightion/tailscale2otel/commit/f780ca545507fdd9efa6551cb3558cb0c76da2ed))
* **docs:** redact live tailnet recon details from tracked files ([5ded0e6](https://github.com/rknightion/tailscale2otel/commit/5ded0e6918620a3f3376247952fc4a49116c7d11))
* **flowlog:** bound rollup accumulator memory between flushes ([629b111](https://github.com/rknightion/tailscale2otel/commit/629b1112858e54de9f78481c16bf77775b5a3a8f))
* **grafana:** correct policy/config, network & diagnostics panels ([4bfd717](https://github.com/rknightion/tailscale2otel/commit/4bfd7178a0041bfd36312bda10b10297e32bf914))
* **grafana:** show 0 not "No data" for empty audit-count stats ([a0c26a2](https://github.com/rknightion/tailscale2otel/commit/a0c26a2d1b11a623cce84ba2c1a9ab61e9ab04c1))
* **grafana:** stabilize panels across redeploys (strip service_version) ([2224bce](https://github.com/rknightion/tailscale2otel/commit/2224bcee8cfe3a4bc18751ee5711cfe16f7d2811))
* guard main snapshot publishing ([44ee52e](https://github.com/rknightion/tailscale2otel/commit/44ee52e393a8a4fde1a8311d6497836b09489094))
* **helm:** disable ServiceAccount token automount by default ([289a0fd](https://github.com/rknightion/tailscale2otel/commit/289a0fdc696886910d217c3b40486505da931bed))
* **nodemetrics:** bound discovered scrape work ([2770030](https://github.com/rknightion/tailscale2otel/commit/277003093a457d9fab9e96f3c8f6565199879f76))
* **nodemetrics:** unique short MagicDNS instance labels + collision guard ([f578e54](https://github.com/rknightion/tailscale2otel/commit/f578e549f42f3450fa296e582edaa65d251b7a10))
* reserve node metrics identity label ([#16](https://github.com/rknightion/tailscale2otel/issues/16)) ([d439c38](https://github.com/rknightion/tailscale2otel/commit/d439c38ca9924c8369fe1e1cfe30ef16c2ec4067))
* restrict main snapshot publishing to main ref ([1e58858](https://github.com/rknightion/tailscale2otel/commit/1e588584d88c7478829b0d45aaab3e47b934f1e5))
* **security:** harden receivers, scraper, TLS, and Helm from security review ([b743858](https://github.com/rknightion/tailscale2otel/commit/b743858103015ecc9d3e176fe820ed038b11235c))
* **selfobs:** guard cardinality reporter against non-positive interval to prevent panic ([cf1d7f4](https://github.com/rknightion/tailscale2otel/commit/cf1d7f4626c7f314994dd5318ff2c4aaec29583f))
* **stream:** cap zstd decoder back-reference window at the body limit ([bfde16b](https://github.com/rknightion/tailscale2otel/commit/bfde16bd55fbab295650062c4b4e056cc9ef9473))
* **telemetry:** drop OTLP→Prometheus colliding labels and log export errors ([874cf1b](https://github.com/rknightion/tailscale2otel/commit/874cf1bb4f2fa1c6ae9fa0c9f00a4441641eafe0))
* **telemetry:** stop emitting redundant service.version on build_info ([d82d71d](https://github.com/rknightion/tailscale2otel/commit/d82d71d72084788942213149d61d3eabe7cd50e2))
* **webhook:** bound request bodies pre-auth and add server timeouts ([92348f4](https://github.com/rknightion/tailscale2otel/commit/92348f4517fac63295aa2ad2edeaaeb661f940bd))
* **webhook:** stop user cross-dedup over-suppressing distinct changes (D11) ([75a2c98](https://github.com/rknightion/tailscale2otel/commit/75a2c98ad245b4c87b449e03b5b8f006cb0de759))
* **webhook:** wire replay-protection tolerance from config (default 5m) ([7ce9cf6](https://github.com/rknightion/tailscale2otel/commit/7ce9cf66cc0e7a1484ad851451abf553dc45c8dc))


### Performance

* **telemetry:** disable unused metric exemplars, add GC tuning knobs ([5e6fce3](https://github.com/rknightion/tailscale2otel/commit/5e6fce32f1c7c1763f08749ea0273e06515e1a9b))


### Refactoring

* **config:** remove dead oauth token_url field ([d21f11c](https://github.com/rknightion/tailscale2otel/commit/d21f11c5b306696e89d97bb2ea874d0281f061e7))
* **config:** remove legacy cardinality.flow_include_ports toggle ([6bc1a56](https://github.com/rknightion/tailscale2otel/commit/6bc1a5647ceb1082123f32e1675de605ab68cade))
* **tsapi:** use min() in computeBackoff ([3e58f5f](https://github.com/rknightion/tailscale2otel/commit/3e58f5f34440eb1f7057e79b02410bab028e87fd))


### Miscellaneous

* **release:** make 0.2.0 the first complete release ([ec62fb1](https://github.com/rknightion/tailscale2otel/commit/ec62fb1b55cec270cd36c7def89f72e3c42687b5))
* **release:** set initial release version to 0.1.0 ([8f1a18e](https://github.com/rknightion/tailscale2otel/commit/8f1a18e1988a268e0996e992ea40b28c91f1b977))
