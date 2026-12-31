# OSH relationship and inventory questions: answer keys (#680)

Six relationship questions ([`relationship-osh.json`](../../relationship-osh.json)) and one inventory question ([`inventory-osh.json`](../../inventory-osh.json)), version 3001 and, since #931 added a step, 3002. The keys did not change.
**Pin:** osh-core `235c0eabf24b6d6137b499b4402943d2794b70e6`, a full clone built by [`corpus-osh-rel.sh`](../../corpus-osh-rel.sh).

Every entry was read by hand in the pinned checkout, with `grep`, `git log` and `git show`, and committed before SemSource or the Java language server had answered any of these questions. Each relationship answer needs two kinds of thing. A relationship question counts as **correct** only when every entry is found; the inventory counts entries.

Code under `src/test` and `src/testFixtures` is never an entry. Where a class and one of its methods are equally good names for a use, either is accepted.

## OR01: code, docs

**Question:** Which classes outside tests and test fixtures extend OSH's AbstractSensorModule, and which sections of the guides explain it?

| Id | Entry | Where | Why |
| --- | --- | --- | --- |
| E1 | `SWEVirtualSensor` | `sensorhub-service-swe/src/main/java/org/sensorhub/impl/sensor/swe/SWEVirtualSensor.java:51-300` | extends it, in the SWE service module |
| E2 | `SensorSystem` | `sensorhub-core/src/main/java/org/sensorhub/impl/sensor/SensorSystem.java:54-339` | extends it, in core |
| D1 | `AbstractSensorModule` | `sensorhub-core/src/site/markdown/sensor-api.md:87-112` | its own section, with the SensorML workflow under it |
| D2 | `ISensorModule` | `sensorhub-core/src/site/markdown/sensor-api.md:21-42` | introduces it as the partial implementation (line 41) |
| D3 | `The Sensor Module Class` | `sensorhub-core/src/site/markdown/your-first-sensor.md:76-122` | the tutorial derives from it |

Traps: `FakeSensor` extends it too but sits under `src/testFixtures`. `DefaultLocationOutput` and others only read its constants.

## OR02: docs, commit

**Question:** OSH's guides tell the author of a sensor network driver to implement IMultiSourceDataProducer. Where do they say so, and which commit removed that interface from the code?

| Id | Entry | Where | Why |
| --- | --- | --- | --- |
| D1 | `sensornet-api § Sensor Network API` | `sensorhub-core/src/site/markdown/sensornet-api.md:1-15` | the page's introduction (line 6) and Entities (line 11) both name it |
| C1 | commit | `c0dc771f3` | 2021-09-18, deletes the file; its message says "MultiProducer interface" |

Traps: The doc is stale: no Java file names the interface at the pin. The commit that added it, cf0ad4b23 (2015), is not the answer.

## OR03: config, code

**Question:** Which Gradle file declares the deep-cloning library (com.rits.cloning), at which version, and which classes use it?

| Id | Entry | Where | Why |
| --- | --- | --- | --- |
| B1 | `io.github.kostaskougios:cloning:1.10.3` | `lib-ogc/swe-common-core/build.gradle:10` | an `api` dependency of swe-common-core, reaching the others through it |
| U1 | `ConfigCloner` | `sensorhub-core/src/main/java/org/sensorhub/utils/ConfigCloner.java:21-78` | subclasses Cloner |
| U2 | `ModulePermissions` | `sensorhub-core/src/main/java/org/sensorhub/impl/security/ModulePermissions.java:21-109` | clones itself at line 103 |
| U3 | `ProcessFlowDiagram` | `sensorhub-webui-core/src/main/java/org/sensorhub/ui/ProcessFlowDiagram.java:34-511` | clones the process chain at line 134 |
| U4 | `SMLUtils` | `lib-ogc/sensorml-core/src/main/java/org/vast/sensorML/SMLUtils.java:63-592` | getExecutableInstance, lines 329-331 |

Traps: `ModuleConfigBase.clone` uses `ConfigCloner`, not the library. `sensorhub-utils-kryo/build.gradle` has the word cloning in its description.

## OR04: config, code

**Question:** Which Gradle file declares Lucene, at which version, which class uses it, and which datastore classes build that class?

| Id | Entry | Where | Why |
| --- | --- | --- | --- |
| B1 | `org.apache.lucene:lucene-analyzers-common:8.11.2` | `sensorhub-datastore-h2/build.gradle:8` | declared with OSH's own `embeddedApi` configuration |
| U1 | `FullTextIndex` | `sensorhub-datastore-h2/src/main/java/org/sensorhub/impl/datastore/h2/index/FullTextIndex.java:23-194` | the only class importing Lucene |
| S1 | `MVBaseResourceStoreImpl` | `sensorhub-datastore-h2/src/main/java/org/sensorhub/impl/datastore/h2/MVBaseResourceStoreImpl.java:76-106` | builds it at line 103 |
| S2 | `MVBaseFeatureStoreImpl` | `sensorhub-datastore-h2/src/main/java/org/sensorhub/impl/datastore/h2/MVBaseFeatureStoreImpl.java:113-196` | builds it at line 193 |
| S3 | `MVDataStreamStoreImpl` | `sensorhub-datastore-h2/src/main/java/org/sensorhub/impl/datastore/h2/MVDataStreamStoreImpl.java:85-216` | builds it at line 204 |
| S4 | `MVCommandStreamStoreImpl` | `sensorhub-datastore-h2/src/main/java/org/sensorhub/impl/datastore/h2/MVCommandStreamStoreImpl.java:86-219` | builds it at line 205 |

Traps: Subclasses of the two base stores are not asked for.

## OR05: commit, code

**Question:** Which commit introduced OSH's ConfigValidator, and where does the code run it on a module's configuration?

| Id | Entry | Where | Why |
| --- | --- | --- | --- |
| C1 | commit | `c49cd27d4` | 2021-09-22, adds the class, its test and its caller |
| U1 | `beforeInit` | `sensorhub-core/src/main/java/org/sensorhub/impl/module/AbstractModule.java:440-444` | beforeInit runs it before every module's doInit |

Traps: `TestConfigValidator` also calls it, and is a test.

## OR06: commit, code

**Question:** Which commit added ${...} variable expansion to OSH's module configuration file, and which code outside tests expands variables today?

| Id | Entry | Where | Why |
| --- | --- | --- | --- |
| C1 | commit | `ee2ec047f` | 2021-08-24, adds expand and its first caller |
| U1 | `nextString` | `sensorhub-core/src/main/java/org/sensorhub/impl/module/ModuleConfigJsonFile.java:340-356` | expands every string read from the config file |
| U2 | `getKeyStoreInfo` | `sensorhub-core/src/main/java/org/sensorhub/impl/service/HttpServer.java:463-480` | the key store path, password and alias |
| U3 | `getTrustStoreInfo` | `sensorhub-core/src/main/java/org/sensorhub/impl/service/HttpServer.java:482-496` | the trust store path and password |

Traps: `CurieResolver.expand` is a different method. `expand` has two overloads in one class with different callers, so no entry here can raise a wrong assertion by itself; those lists are read by hand.

## OI01: code, docs, commits

**Question:** What in OSH implements replay of historical observations at a chosen speed, in both the SOS and the Connected Systems services, which doc describes it, and which commits since 2020 added or fixed it?

| Id | Entry | Where | Why |
| --- | --- | --- | --- |
| R1 | `isReplayRequest` | `sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSProviderUtils.java:67-70` | SOS: does the request carry the replay parameter |
| R2 | `getReplaySpeed` | `sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSProviderUtils.java:73-82` | SOS: parses the speed |
| R3 | `isStreamingRequest` | `sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSProviderUtils.java:61-64` | SOS: treats a replay as a stream |
| R4 | `handleRequest` | `sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/SOSServlet.java:512-583` | SOS: no timeout for a replay (line 540) |
| R5 | `getResults` | `sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/HistoricalDataProvider.java:190-238` | SOS: picks the replay subscription |
| R6 | `StreamReplaySubscription` | `sensorhub-service-swe/src/main/java/org/sensorhub/impl/service/sos/HistoricalDataProvider.java:54-138` | SOS: paces the records |
| R7 | `subscribe` | `sensorhub-service-consys/src/main/java/org/sensorhub/impl/service/consys/obs/ObsHandler.java:222-265` | Connected Systems: parses replaySpeed |
| R8 | `startReplayStream` | `sensorhub-service-consys/src/main/java/org/sensorhub/impl/service/consys/obs/ObsHandler.java:369-456` | Connected Systems: paces the records |
| D1 | `Replay Extension` | `sensorhub-service-swe/src/site/markdown/sos-temporal-filtering.md:42-48` | the only doc |
| C1 | commit | `5d8dc4ff4` | 2020-11-30, SOS support added back |
| C2 | commit | `370e89911` | 2021-10-08, replay over WebSocket in the API that became Connected Systems |
| C3 | commit | `93d72e4b2` | 2021-10-13, fixes replay filtered by result time |
| C4 | commit | `c70910b32` | 2022-06-26, fixes SOS replay above 10x |

Traps: The two services share no code: only the parameter name joins them. Not entries: the five 2015 commits (the question asks since 2020), 54885d2dc (copies the module whole), `AbstractResultSerializerSwe` (calls `isStreamingRequest`, never looks at replay itself), tests, and JSON readers that use the word replay for buffering.
