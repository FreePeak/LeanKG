# Changelog

## [0.45.4](https://github.com/FreePeak/LeanKG/compare/v0.45.3...v0.45.4) (2026-12-31)


### Bug Fixes

* **implementers:** follow packages not named like their folder ([#688](https://github.com/FreePeak/LeanKG/issues/688)) ([ed866d1](https://github.com/FreePeak/LeanKG/commit/ed866d1552ac27df590114bb00c64a430df7b655))

## [0.45.3](https://github.com/FreePeak/LeanKG/compare/v0.45.2...v0.45.3) (2026-12-31)


### Bug Fixes

* **implementers:** follow generic definitions, error and this build's types ([#686](https://github.com/FreePeak/LeanKG/issues/686)) ([5edcb62](https://github.com/FreePeak/LeanKG/commit/5edcb62a9849379e5f51e61afe44002d00bc2eed))

## [0.45.2](https://github.com/FreePeak/LeanKG/compare/v0.45.1...v0.45.2) (2026-12-31)


### Bug Fixes

* **implementers:** follow Go aliases and the selector rule ([#683](https://github.com/FreePeak/LeanKG/issues/683)) ([fe23ab8](https://github.com/FreePeak/LeanKG/commit/fe23ab870361d7e5ace897d148e64ae81eb8661f))
* **implementers:** see every binding of a name in TypeScript ([#682](https://github.com/FreePeak/LeanKG/issues/682)) ([94a1542](https://github.com/FreePeak/LeanKG/commit/94a15424a6d57479a8afd6bbdc35773c9bbf1d56))

## [0.45.1](https://github.com/FreePeak/LeanKG/compare/v0.45.0...v0.45.1) (2026-12-31)


### Bug Fixes

* **implementers:** read a proven arrow return type as no binding ([#677](https://github.com/FreePeak/LeanKG/issues/677)) ([1575893](https://github.com/FreePeak/LeanKG/commit/15758938a373f3b3828a09ae2099f2294a83bdf5))
* **implementers:** read the names of imports, never guess between two ([#678](https://github.com/FreePeak/LeanKG/issues/678)) ([0796f47](https://github.com/FreePeak/LeanKG/commit/0796f47e94dd844ad1e53e6e2298bda421941def))
* **index:** keep a module's directories when a go.mod replace points into it ([#679](https://github.com/FreePeak/LeanKG/issues/679)) ([6b9ec98](https://github.com/FreePeak/LeanKG/commit/6b9ec982ae166a5401f44eabd61c7f260a9a0bcf))

## [0.45.0](https://github.com/FreePeak/LeanKG/compare/v0.44.0...v0.45.0) (2026-12-30)


### Features

* **callers:** show the line and the variable of a row in a module's own text ([#673](https://github.com/FreePeak/LeanKG/issues/673)) ([6038f48](https://github.com/FreePeak/LeanKG/commit/6038f482b791e27c511569505b3652d50fbdf57f))


### Bug Fixes

* **callers:** show the file's own line beside file:line ([#675](https://github.com/FreePeak/LeanKG/issues/675)) ([399042c](https://github.com/FreePeak/LeanKG/commit/399042cf95856c703315fc882ebfc7318d87f06d))
* **federation:** name the remote without its credentials in what push and pull print ([#672](https://github.com/FreePeak/LeanKG/issues/672)) ([1ae4ff0](https://github.com/FreePeak/LeanKG/commit/1ae4ff01443438de6da2788c1911f4003ba5f3fd))

## [0.44.0](https://github.com/FreePeak/LeanKG/compare/v0.43.0...v0.44.0) (2026-12-30)


### Features

* lightweight code map and agent hub ([#666](https://github.com/FreePeak/LeanKG/issues/666)) ([2a23277](https://github.com/FreePeak/LeanKG/commit/2a23277902aa2657c5cfda3cb50f90f282be9210))
* put the next step into the first answer and judge answers on the dashboard ([#668](https://github.com/FreePeak/LeanKG/issues/668)) ([8756ec9](https://github.com/FreePeak/LeanKG/commit/8756ec9f9f2778d128512dde315bb596fd6387e8))


### Bug Fixes

* **index:** keep the reason when the memory ceiling ends a run early ([#669](https://github.com/FreePeak/LeanKG/issues/669)) ([a1c31be](https://github.com/FreePeak/LeanKG/commit/a1c31be3232a9ae528e003a73f073a21d59b1ef2))
* **store:** make a new store whole or not at all and say why a run stopped ([#671](https://github.com/FreePeak/LeanKG/issues/671)) ([1a3530e](https://github.com/FreePeak/LeanKG/commit/1a3530e80ccca7a68e1e1b812d2b8e6ef9b2ee28))

## [0.43.0](https://github.com/FreePeak/LeanKG/compare/v0.42.0...v0.43.0) (2026-12-22)


### Features

* **scripts:** add instruction-file lint for CLAUDE.md and AGENTS.md ([#648](https://github.com/FreePeak/LeanKG/issues/648)) ([72f0563](https://github.com/FreePeak/LeanKG/commit/72f0563339a207e0b5011599db002cf25229531d))
* **store:** default to one shared SQLite store per user ([#656](https://github.com/FreePeak/LeanKG/issues/656)) ([e5a2c96](https://github.com/FreePeak/LeanKG/commit/e5a2c96dbe1e113ed01cdc6ef458ab8bab8225df))


### Bug Fixes

* **memory:** make agent memory save and recall usable from Claude Code ([#650](https://github.com/FreePeak/LeanKG/issues/650)) ([1ed0d52](https://github.com/FreePeak/LeanKG/commit/1ed0d52d929253fb037c69cc484e6b0a5cdd3fa1))
* retract module versions published before v0.43.0 ([#662](https://github.com/FreePeak/LeanKG/issues/662)) ([2768258](https://github.com/FreePeak/LeanKG/commit/2768258bf62bc483240d45b1e514587e74f9e3ec))

## [0.42.0](https://github.com/FreePeak/LeanKG/compare/v0.41.0...v0.42.0) (2026-11-29)


### Features

* **index:** cross-package Go call graph, package imports and accurate callers ([#602](https://github.com/FreePeak/LeanKG/issues/602)) ([4a9b925](https://github.com/FreePeak/LeanKG/commit/4a9b92591cc947685f55338096c2e7b67ae8b7a7))

## [0.41.0](https://github.com/FreePeak/LeanKG/compare/v0.40.0...v0.41.0) (2026-11-29)


### Features

* **query:** add findings action for storybook review points ([#629](https://github.com/FreePeak/LeanKG/issues/629)) ([b701e2e](https://github.com/FreePeak/LeanKG/commit/b701e2e57ffd622ef30b25ffc482b693515507d9))


### Bug Fixes

* **findings:** reject dash-prefixed git refs and run the PG leg of TestElementsInFile in the gate ([#632](https://github.com/FreePeak/LeanKG/issues/632)) ([571f754](https://github.com/FreePeak/LeanKG/commit/571f754c20b07bc63492d9db4d8d4a9f8e2d25fb))
* **index:** resolve Room table names and Hilt provided types ([#633](https://github.com/FreePeak/LeanKG/issues/633)) ([e677108](https://github.com/FreePeak/LeanKG/commit/e677108062fdd506c396cd2c4297d928b8816abb))


### Performance Improvements

* **core:** avoid a git subprocess on every answer for head_sync ([#608](https://github.com/FreePeak/LeanKG/issues/608)) ([99974ba](https://github.com/FreePeak/LeanKG/commit/99974ba21863d4b2c0b5e5223fc934fdcb624727))

## [0.40.0](https://github.com/FreePeak/LeanKG/compare/v0.39.0...v0.40.0) (2026-11-29)


### Features

* **memory:** isolate sensitive projects in private per-project banks ([a8c27d3](https://github.com/FreePeak/LeanKG/commit/a8c27d366f7d759f766eb9b301ec584121f0d1ec))
* **memory:** isolate sensitive projects in private per-project banks ([39b5713](https://github.com/FreePeak/LeanKG/commit/39b57136c48fe1bce584203eea12c27fad7249a9))


### Bug Fixes

* **memory:** keep the full caller directory in the hint up to 400 characters ([38f363f](https://github.com/FreePeak/LeanKG/commit/38f363f6b64985bddde2037abff1d5df5cff394c))
* **memory:** keep the full caller directory in the hint up to 400 characters ([f19b6ac](https://github.com/FreePeak/LeanKG/commit/f19b6acab8abe9e9074360252c4e69fc1f328a21))

## [0.39.0](https://github.com/FreePeak/LeanKG/compare/v0.38.0...v0.39.0) (2026-11-28)


### Features

* **ccmemory:** make LeanKG the Claude Code memory authority ([0007aaa](https://github.com/FreePeak/LeanKG/commit/0007aaac5daee6e9663f2fff75b1702c390913e0))
* **ccmemory:** make LeanKG the Claude Code memory authority ([9a9448e](https://github.com/FreePeak/LeanKG/commit/9a9448efadc09760af7300d5f7cd83e84b594b0a))

## [0.38.0](https://github.com/FreePeak/LeanKG/compare/v0.37.2...v0.38.0) (2026-11-28)


### Features

* **ccmemory:** discover, identity, sync plan and apply, migrate (CAM-04, CAM-05, CAM-09, CAM-10, CAM-20) ([809ef8d](https://github.com/FreePeak/LeanKG/commit/809ef8dabdc70e4f41aa03822b8c6a61b5ce72d2))
* **ccmemory:** scoped recall over the central banks (CAM-12) ([3c96a3b](https://github.com/FreePeak/LeanKG/commit/3c96a3b53845b0c3e9688553364d10dd6a1b20ac))
* central agent memory recall (CAM-12..CAM-15) ([af3f6f3](https://github.com/FreePeak/LeanKG/commit/af3f6f3549cb181894162f97b91591e45e8e5eaa))
* central agent memory SessionStart hook, install registration and docs (CAM-16..CAM-19) ([9b2e50c](https://github.com/FreePeak/LeanKG/commit/9b2e50c7ab103810526ade3dc4cc8e012de0f403))
* central agent memory sync and migrate (CAM-02..CAM-11, CAM-20) ([89b7a5d](https://github.com/FreePeak/LeanKG/commit/89b7a5d035b639a07a4f4b271d45b92252e7f198))
* **cli:** leankg memory hook with telemetry (CAM-16, CAM-18) ([ba4d693](https://github.com/FreePeak/LeanKG/commit/ba4d693987a8d7869da82dcca62b943215716dcc))
* **cli:** leankg memory recall (CAM-15) ([935c740](https://github.com/FreePeak/LeanKG/commit/935c7408ac8b7a1875bc6c3d62b4ff7b472d23e3))
* **cli:** leankg memory sync and migrate (CAM-11, CAM-20) ([6fbdcc6](https://github.com/FreePeak/LeanKG/commit/6fbdcc63d5e9beac05ce4b54f83feb03fc1f3ec7))
* **core:** agent_recall memory query command (CAM-13) ([cdfa16e](https://github.com/FreePeak/LeanKG/commit/cdfa16e19268255b4f244dacb2cea70adbc95c49))
* hook-only install mode and deny-list loading in serve (follow-ups to central agent memory) ([575c544](https://github.com/FreePeak/LeanKG/commit/575c5444d47e4df4f5ea91f4e135326b5781aecd))
* **install:** add --hook-only to register the memory hook without the MCP entry ([ebae84e](https://github.com/FreePeak/LeanKG/commit/ebae84ea111e84b7998036ac8404c4d2e72e1b3d))
* **install:** register the memory SessionStart hook (CAM-17) ([075bccb](https://github.com/FreePeak/LeanKG/commit/075bccbad6e91ac9dfc9346e70d3b477bec0cda0))
* **mcp:** answer agent_recall server-level and wire serve (CAM-14) ([9dad155](https://github.com/FreePeak/LeanKG/commit/9dad1550dc7e4684861e4fbe35413c26d58f97b2))
* **memory:** batch document delete and InjectBanks (CAM-07, CAM-08) ([3d76ed4](https://github.com/FreePeak/LeanKG/commit/3d76ed45ffaf1c699218c7a94ceaf21b394d9fdb))
* **memory:** user deny-list in Redact and global root helper (CAM-06) ([9566c55](https://github.com/FreePeak/LeanKG/commit/9566c5531f04a0abfb3aaedd4b3a35f6ddd7c190))
* **serve:** load the central deny-list at startup ([0e9a53d](https://github.com/FreePeak/LeanKG/commit/0e9a53d841d6be8198a7d0fd20278cea519cc570))
* **sessionlink:** export Claude Code projects root and slug (CAM-02) ([2c793e3](https://github.com/FreePeak/LeanKG/commit/2c793e3c798dc4db7045ed6a7dac3c134fc4750d))


### Bug Fixes

* **ccmemory:** discovery honors the sync budget; a cancelled scan writes and deletes nothing ([8f0380e](https://github.com/FreePeak/LeanKG/commit/8f0380ef866852f1cff681f526973439ec2e28cc))
* **ccmemory:** install the deny-list before the migrate scope check ([d1ff89d](https://github.com/FreePeak/LeanKG/commit/d1ff89de2c793c8f41d7199fc255c69d0dce27d8))
* **ccmemory:** match scoped sync against the masked project slug (CAM-10) ([7a9609c](https://github.com/FreePeak/LeanKG/commit/7a9609c86d92e65d98d3801ad940e14fe33206c0))
* **ccmemory:** never delete rows of a project whose scan failed (CAM-10, CAM-20) ([e6dc1b0](https://github.com/FreePeak/LeanKG/commit/e6dc1b0379e7930921a8594fe6ebcf924364ddf6))
* **ccmemory:** no home path in handle errors; reject relative identity; cap recall limit (CAM-12, CAM-13) ([ccb2156](https://github.com/FreePeak/LeanKG/commit/ccb21564858110cf015c7f40a028f79b4549297b))
* **core:** name no project on a cross-repository agent_recall answer; one command constant (CAM-13) ([ec011f2](https://github.com/FreePeak/LeanKG/commit/ec011f29d7e85b4c090c2a4945b2876733ad4d30))
* **core:** refuse agent_recall for restricted callers on every transport (CAM-13, CAM-14) ([8a20271](https://github.com/FreePeak/LeanKG/commit/8a202718f6d9d8f77bbaff6c4de5d24bc07b0f6b))
* **install:** honor CLAUDE_CONFIG_DIR, match only the leankg binary, keep file mode, reject non-object settings (CAM-17) ([62198be](https://github.com/FreePeak/LeanKG/commit/62198be2842200fb9c8f030acf019c7d24daec6d))
* **memory:** compact one-line hook injection; never let an oversize memory suppress the block (CAM-16) ([f8ceae2](https://github.com/FreePeak/LeanKG/commit/f8ceae200f0fd05538749e163551f5eb678189f4))
* **memory:** limit post-sync compaction to cc- banks (CAM-11, CAM-20) ([da89448](https://github.com/FreePeak/LeanKG/commit/da894483e1179e6dc4c247811044ebea7d10762f))
* **memory:** recover in the memory hook; widen wall-clock test margins (CAM-16) ([d368e9c](https://github.com/FreePeak/LeanKG/commit/d368e9cbf7cd462ffc50a039fd806fd84238e1cd))
* **memory:** review fixes for hook-only install and deny-list ([7e67b9a](https://github.com/FreePeak/LeanKG/commit/7e67b9a0b61375cd7ee96dd0f4fe7863b36f1ae2))
* **memory:** run post-sync compaction inside the sync lock; reject empty-matching deny-list patterns (CAM-06, CAM-11) ([c8947b0](https://github.com/FreePeak/LeanKG/commit/c8947b0437e4f9582370ef8d16371e0573b62de9))
* **serve:** wire central memory only when it cannot be reached anonymously (CAM-14) ([597a336](https://github.com/FreePeak/LeanKG/commit/597a336580accfa8b36d155125ceb7e4057fcb34))

## [0.37.2](https://github.com/FreePeak/LeanKG/compare/v0.37.1...v0.37.2) (2026-11-25)


### Bug Fixes

* **auth:** REST 401 for a bearer token names the token, not the login ([e483c92](https://github.com/FreePeak/LeanKG/commit/e483c92013c6811cbee3a914075c051c540c1b2a))
* **hosted:** no host paths in project errors, clearer 401 hint, public REST /health ([0af6624](https://github.com/FreePeak/LeanKG/commit/0af66246f9e18412307c91e735aa9af56cd92d9e))
* **projects:** hosted unknown-project errors name projects, never paths ([e48b63c](https://github.com/FreePeak/LeanKG/commit/e48b63c6a6ef57765c7e425a71756913b02f16a1))
* **rest:** hosted /health answers without a token ([02be894](https://github.com/FreePeak/LeanKG/commit/02be894caa500df1e2d08ab053e0ddd1206ca741))

## [0.37.1](https://github.com/FreePeak/LeanKG/compare/v0.37.0...v0.37.1) (2026-11-24)


### Bug Fixes

* **hosted:** build routed handlers per project instance ([0ed131c](https://github.com/FreePeak/LeanKG/commit/0ed131c0932dbf5f9023d2c622452173b7317c10))
* **hosted:** restore claimed projects into the router at startup ([765f95e](https://github.com/FreePeak/LeanKG/commit/765f95e950cbeb85c8a2834b09600fcc63cf167f))
* **hosted:** restore registrations at startup and hold the open-project cap ([5c4bf51](https://github.com/FreePeak/LeanKG/commit/5c4bf51bf6cc2af79935512ff470e47a2eb557eb))
* **hosted:** typed refusal for graph writes on routed projects ([b132641](https://github.com/FreePeak/LeanKG/commit/b132641fb687defcd127fc7a692a34b3ac116cb6))
* **projects:** hold the open-project cap when leases are released ([e9de076](https://github.com/FreePeak/LeanKG/commit/e9de076cbab92fdf0063138f43dd7679f6ce1727))

## [0.37.0](https://github.com/FreePeak/LeanKG/compare/v0.36.0...v0.37.0) (2026-11-24)


### Features

* **auth:** enforce per-project token grants and report access on every answer ([d9a5737](https://github.com/FreePeak/LeanKG/commit/d9a5737e80c880045b4198088cd7d7ee5bc2df49))
* **auth:** enforce per-project token grants on every project-selecting surface ([d361385](https://github.com/FreePeak/LeanKG/commit/d3613858fbc3f8387716bc7bab3354f6cb8e57fb))
* **bench:** pin the cross_tool benchmark and add a three-arm run ([57150d3](https://github.com/FreePeak/LeanKG/commit/57150d345ab1ae134e7840b0bb286c563664a91f))
* **bench:** pin the cross_tool benchmark and add a three-arm run ([2d2da13](https://github.com/FreePeak/LeanKG/commit/2d2da13cbdc9a256b48cf9afe0dd068625ae98d1))
* **connect:** write an env-var Authorization header for remote entries ([9b1c0d3](https://github.com/FreePeak/LeanKG/commit/9b1c0d3e930fb52a35acf087330ea6603d99567e))
* **core:** report the caller's access on every query answer ([3557c96](https://github.com/FreePeak/LeanKG/commit/3557c96e79cd7c627864817b6df8f2c4e0e4e569))
* **core:** stamp retrieval and freshness on every query answer ([0af7aa2](https://github.com/FreePeak/LeanKG/commit/0af7aa2b4ddce39f6b071c62d7bc529e67f7a90e))
* **core:** stamp retrieval and freshness on every query answer ([bbca84f](https://github.com/FreePeak/LeanKG/commit/bbca84f01261c07f5cd37ff9127e8acfb2f773fa))
* **embed:** redact secrets from documents before embedding ([53e599e](https://github.com/FreePeak/LeanKG/commit/53e599e4dba1fd40207fd1648822bb94fe1cb018))
* hosted multi-tenant serving hooks ([f698b72](https://github.com/FreePeak/LeanKG/commit/f698b72e9781b71939b44d41777a0e729d181775))
* **mcp:** enforce org ownership on project selection ([1da4c6c](https://github.com/FreePeak/LeanKG/commit/1da4c6cbd03092008182c286631ad6cc7ac063da))
* **projects:** add runtime Add/Remove and LRU eviction of open projects ([35533ca](https://github.com/FreePeak/LeanKG/commit/35533ca8d1a588f0abceb212f186beab6923edfd))
* **rest:** admin project registration with org ownership ([50e9276](https://github.com/FreePeak/LeanKG/commit/50e92764af82b111e989f28d6c72590499e7013d))
* **serve:** add --hosted mode ([61aa141](https://github.com/FreePeak/LeanKG/commit/61aa141c9be521fce885111d6a0b3fdd38afcb12))
* **store:** cap the per-project Postgres pool at 2 connections ([a83c788](https://github.com/FreePeak/LeanKG/commit/a83c788da8fb147ee40b22f3d1edc30bb3ea9f39))


### Bug Fixes

* **auth:** a store failure does not count toward the login lockout ([2769c7e](https://github.com/FreePeak/LeanKG/commit/2769c7e3b1b195a9dedbaa2dac05156d3eff6065))
* **auth:** answer a register store failure generically and log the cause ([9301276](https://github.com/FreePeak/LeanKG/commit/93012765cc9228faa6178abe47682c80b629b5ae))
* **auth:** answer store failures generically on every auth route ([695323b](https://github.com/FreePeak/LeanKG/commit/695323b5300daaa70ea9c0f1820fdf99734c2cb5)), closes [#586](https://github.com/FreePeak/LeanKG/issues/586)
* **auth:** cap public auth request bodies at 1 MiB with 413 ([402b3c9](https://github.com/FreePeak/LeanKG/commit/402b3c9be748c3fb474e01dc4bfb3c4d3817815a))
* **auth:** gate auth write paths and harden registration and token listing ([e9444e1](https://github.com/FreePeak/LeanKG/commit/e9444e1be51a4cdd1ca22cbf40afd411b237953c))
* **auth:** keep project grants through token minting and hide the registry path ([a809dea](https://github.com/FreePeak/LeanKG/commit/a809deaa32ece8a111b7a09055aaf1a5f9a026cd))
* **auth:** refuse token issuance from a process caller that cannot write ([60dc02f](https://github.com/FreePeak/LeanKG/commit/60dc02ff5e56fd94a4de507ed2826086e95da226))
* **auth:** spend hashing work on duplicate registration ([b27a629](https://github.com/FreePeak/LeanKG/commit/b27a629851f16e70259d88f38bd06d14ce22ae73))
* **bench:** fail closed on unlocked repos and describe the byte metric accurately ([ff2d607](https://github.com/FreePeak/LeanKG/commit/ff2d607edbce8904b294799e1de93f7e4cabd9c3))
* **cancel:** exit 130 on cancelled runs and honour ctx in the index walk ([806310e](https://github.com/FreePeak/LeanKG/commit/806310ec977d351c236d4eada4b08cef3eb21fdb))
* **cancel:** exit 130 when a run's child is killed by SIGINT or SIGTERM ([8cbf54d](https://github.com/FreePeak/LeanKG/commit/8cbf54d8531899ba971f581208ffcceaa0a6db6b)), closes [#589](https://github.com/FreePeak/LeanKG/issues/589)
* **cancel:** keep ctx.Err, not ctx, in the gitobj Reader ([217313f](https://github.com/FreePeak/LeanKG/commit/217313f7a47a9c26e1b0cbc65f3e3cbe1c9cda6d)), closes [#589](https://github.com/FreePeak/LeanKG/issues/589)
* **cli:** leankg-embed help exits 0 and surplus positional is a labelled usage error ([b5d8ad5](https://github.com/FreePeak/LeanKG/commit/b5d8ad504c8c1d42f0ac757e21990eda8227cf3e)), closes [#592](https://github.com/FreePeak/LeanKG/issues/592)
* **cli:** read the PG URL from leankg.yaml in multi-project serve and the registry sweep ([3f5676e](https://github.com/FreePeak/LeanKG/commit/3f5676e8133e5e782abe44b0a25b0ff7e40bf2e0)), closes [#592](https://github.com/FreePeak/LeanKG/issues/592)
* **cli:** report flag errors once, wrap store errors, add repo hygiene guard ([41c72cb](https://github.com/FreePeak/LeanKG/commit/41c72cb6a4a86586b8a1f923f490a388fdf08389))
* **cmd:** pass the caller ctx to language activation in openEngine ([d0e6be1](https://github.com/FreePeak/LeanKG/commit/d0e6be1efb05ead03572d1e9303b4cae36fe0e6a)), closes [#590](https://github.com/FreePeak/LeanKG/issues/590)
* **core:** count conflict separator only inside an open conflict block ([9841199](https://github.com/FreePeak/LeanKG/commit/9841199bd43c8885666388378bbe5761d73443b4)), closes [#592](https://github.com/FreePeak/LeanKG/issues/592)
* **core:** degrade freshness on a count error and tighten the provenance test ([7256e5e](https://github.com/FreePeak/LeanKG/commit/7256e5e01813af74a6c2d66b82c665f0304204b4))
* **core:** degrade freshness on a count error and tighten the provenance test ([ffb3a1f](https://github.com/FreePeak/LeanKG/commit/ffb3a1f9dcdf55f5d6012c3bb75e5ce3f557b406))
* **dual-engine:** keep the e2e fixture out of the real portfolio registry ([85c0e1d](https://github.com/FreePeak/LeanKG/commit/85c0e1da7df61f770d77457712a1f2ac7574d934))
* **embed:** cancel the embed ledger cleanly and reuse the started provider ([c2ae754](https://github.com/FreePeak/LeanKG/commit/c2ae754503c5de6d631707b1ea2ecb7ad6c84e0e))
* **embed:** let a cancelled Probe waiter return at once ([a8f7be4](https://github.com/FreePeak/LeanKG/commit/a8f7be44fbdf527a23afcf3c73623122c0eb67c0)), closes [#587](https://github.com/FreePeak/LeanKG/issues/587)
* **http:** cap ConnectRPC and federation push bodies at 1 MiB ([4f9a526](https://github.com/FreePeak/LeanKG/commit/4f9a52642bb2c0227e8d4949864fb1d4cad6776e)), closes [#590](https://github.com/FreePeak/LeanKG/issues/590)
* **http:** keep driver text out of federation publish faults ([f5b5b97](https://github.com/FreePeak/LeanKG/commit/f5b5b971b9a3942bae6f01e0eac25f8167ea8fb7)), closes [#590](https://github.com/FreePeak/LeanKG/issues/590)
* **http:** keep driver text out of RPC and federation faults ([dd5694f](https://github.com/FreePeak/LeanKG/commit/dd5694fcb2bec32ef7975383067e10c1f6e58209)), closes [#590](https://github.com/FreePeak/LeanKG/issues/590)
* **http:** keep driver text out of server faults and the plain body error ([9df3062](https://github.com/FreePeak/LeanKG/commit/9df3062a76023ba4ee27daf62d61c9f8f7f8d99d)), closes [#590](https://github.com/FreePeak/LeanKG/issues/590)
* **http:** keep the publish relationship cap visible to operators ([e003ae7](https://github.com/FreePeak/LeanKG/commit/e003ae7577e449a42c00ea373339c1cbf19e0a2a)), closes [#590](https://github.com/FreePeak/LeanKG/issues/590)
* **http:** move the query-graph budget clamp into core ([2932cce](https://github.com/FreePeak/LeanKG/commit/2932ccef36a84813151170b24522c793718f5010)), closes [#590](https://github.com/FreePeak/LeanKG/issues/590)
* **http:** return structured errors, cap bodies at 1 MiB, decode through httpx ([b70daa6](https://github.com/FreePeak/LeanKG/commit/b70daa6360c0794a5d4229b1c0ca1d9dbeeb3676))
* **index:** bound spans at the brace, drop comment call edges, order FindExact ([0e14c19](https://github.com/FreePeak/LeanKG/commit/0e14c19e97252d2e53efcd0c67050bc7ded9779d))
* **index:** end spans at the real brace and drop comment call edges ([43539a3](https://github.com/FreePeak/LeanKG/commit/43539a39a29317ca76305a56ed0ec0d4ec1131d5))
* **index:** roll back file records first and count only stored files ([6b954bf](https://github.com/FreePeak/LeanKG/commit/6b954bff511474fae067c978bb312c8d18e8963f)), closes [#591](https://github.com/FreePeak/LeanKG/issues/591)
* **live:** make the harness hermetic and bounded ([e6d78a5](https://github.com/FreePeak/LeanKG/commit/e6d78a5b922400d518b99dee767327d8a34f86dd))
* **memory:** keep redaction to real secret shapes and mask missed ones ([af9328d](https://github.com/FreePeak/LeanKG/commit/af9328d308802ec9ef8391ea3a7d897d87b98f63)), closes [#591](https://github.com/FreePeak/LeanKG/issues/591)
* **memory:** mask bare lkg_ secrets as well as minted tokens ([efe128b](https://github.com/FreePeak/LeanKG/commit/efe128b61fc9873717c21141b184b3292fdcb688)), closes [#591](https://github.com/FreePeak/LeanKG/issues/591)
* **memory:** match pre-redaction bank rows by raw id and keep untouched rows ([bfb13d7](https://github.com/FreePeak/LeanKG/commit/bfb13d7b399ae23cfb0bc00fe9e4af0cc3dfc3bc)), closes [#591](https://github.com/FreePeak/LeanKG/issues/591)
* **memory:** redact lessons and reflections before they are written ([9145085](https://github.com/FreePeak/LeanKG/commit/91450857f148a6cfca6f291f4fd542444b4af079)), closes [#591](https://github.com/FreePeak/LeanKG/issues/591)
* **memory:** redact secrets on write and compaction; roll back cancelled directories ([ad0e4d8](https://github.com/FreePeak/LeanKG/commit/ad0e4d86a99dc8f92aa5a856659192f05a9c2255))
* PR [#585](https://github.com/FreePeak/LeanKG/issues/585) review follow-ups ([#586](https://github.com/FreePeak/LeanKG/issues/586)-[#592](https://github.com/FreePeak/LeanKG/issues/592)) ([f020969](https://github.com/FreePeak/LeanKG/commit/f020969705a41e9bd39aca4d02c69c6725e284a3))
* **projects:** apply the open-project cap only in hosted mode ([36db9eb](https://github.com/FreePeak/LeanKG/commit/36db9eb1d3a14b6a263f3542f7aa9c3ecdd0c39d))
* **rpc:** declare a role for the top-level RPC routes ([38ecf5c](https://github.com/FreePeak/LeanKG/commit/38ecf5c4b92f70d0d33a5fec23a7bbc9273d46f9))
* **serve:** keep URL-only checks off the MCP listener routing ([d2316fb](https://github.com/FreePeak/LeanKG/commit/d2316fbb0790a27d7f4ae53f19ead978d44f93d4))
* **sources:** clean credentialed remotes from existing checkouts ([d5ba9ca](https://github.com/FreePeak/LeanKG/commit/d5ba9ca3b24a21f368dbf8a37d7096d3b6525c11))
* **sources:** pass git credentials by environment, not the clone URL ([bf194d7](https://github.com/FreePeak/LeanKG/commit/bf194d792bb1d5328858a9edd890f9d209c45361))
* **sources:** redact git credentials from errors and progress lines ([a6bcf04](https://github.com/FreePeak/LeanKG/commit/a6bcf043f7c54bcf0b60799bf745425d02368eda))
* **store:** align PostgreSQL FTS, migrations and org knowledge with SQLite ([56257b2](https://github.com/FreePeak/LeanKG/commit/56257b20bb7387ddcb16bb44c520a3821d88f7d8))
* **store:** correct stale pgvector and search comments ([d05f312](https://github.com/FreePeak/LeanKG/commit/d05f312bc52e579ec586e135dae8732f26618bb7)), closes [#588](https://github.com/FreePeak/LeanKG/issues/588)
* **store:** order PostgreSQL FindExact paths by C collation ([c0fe26e](https://github.com/FreePeak/LeanKG/commit/c0fe26eac367d1d07b7c4a86425f2d71063a3e03)), closes [#588](https://github.com/FreePeak/LeanKG/issues/588)
* **store:** realign the knowledge FTS index after every VACUUM ([a3f47b9](https://github.com/FreePeak/LeanKG/commit/a3f47b9b3b573f159c39f3b2d4a94dc0f95ccc6b)), closes [#588](https://github.com/FreePeak/LeanKG/issues/588)
* **store:** return degraded keyword hits with a nil error ([2ce378b](https://github.com/FreePeak/LeanKG/commit/2ce378b5bdee280e3c62c80ada886d4533ee4703)), closes [#588](https://github.com/FreePeak/LeanKG/issues/588)

## [0.36.0](https://github.com/FreePeak/LeanKG/compare/v0.35.3...v0.36.0) (2026-11-18)


### Features

* add authenticate MCP tool and admin bootstrap ([#579](https://github.com/FreePeak/LeanKG/issues/579)) ([c8b8a23](https://github.com/FreePeak/LeanKG/commit/c8b8a23912330220884219354cfded19ca4e24ba))
* add LeanKG self-ontology (concepts and workflows) ([#583](https://github.com/FreePeak/LeanKG/issues/583)) ([52bcce1](https://github.com/FreePeak/LeanKG/commit/52bcce1ff2d59be3265db35efab650d0102d7428))
* index git history (commits, authors, co-change) with history/cochange/churn queries ([#581](https://github.com/FreePeak/LeanKG/issues/581)) ([259efa3](https://github.com/FreePeak/LeanKG/commit/259efa3e286fa463281f480810072df167642d46))
* **store:** replace a file's call and reference edges in place ([3be1244](https://github.com/FreePeak/LeanKG/commit/3be12445b0c10f41b077a62960c9b97b3b8dd2d3))


### Bug Fixes

* hide git history rows from default search and serialize git imports ([#582](https://github.com/FreePeak/LeanKG/issues/582)) ([104d56b](https://github.com/FreePeak/LeanKG/commit/104d56b4e86a5d209279c8d70e97554fe0696004))
* **index:** bump the extractor version so stores that lost edges re-extract once ([5d14958](https://github.com/FreePeak/LeanKG/commit/5d14958bc791997804e55a206c55107a79608166))
* **index:** keep cross-file edges on an incremental index ([6a85512](https://github.com/FreePeak/LeanKG/commit/6a85512b00b29f4cd22f6e7555340d9ebae5f625))
* **index:** keep cross-file edges on an incremental index ([#598](https://github.com/FreePeak/LeanKG/issues/598)) ([c60841b](https://github.com/FreePeak/LeanKG/commit/c60841b8ebaf513ca3538d795d893ff581141a99))
* stop the maintenance fleet at shutdown and pin the reflect mirror detach ([0be2c9e](https://github.com/FreePeak/LeanKG/commit/0be2c9e9a9f5435ae6769aa187ee1e0d3a0886a7))
* stop the maintenance fleet at shutdown and pin the reflect mirror detach ([#596](https://github.com/FreePeak/LeanKG/issues/596)) ([b5df109](https://github.com/FreePeak/LeanKG/commit/b5df1098efcb675d6bd1715a46d2f9b34f3035bf))
* **store:** keep the pgvector extension in public so every project schema sees it ([7cc0ef7](https://github.com/FreePeak/LeanKG/commit/7cc0ef7f52687d9e9f7cc0cd846eefd73ea1f0d6))
* **store:** keep the pgvector extension in public so every project schema sees it ([#597](https://github.com/FreePeak/LeanKG/issues/597)) ([ead2ec5](https://github.com/FreePeak/LeanKG/commit/ead2ec5e5061ece7207dd44e0b0b64686ab60dee))

## [0.35.3](https://github.com/FreePeak/LeanKG/compare/v0.35.2...v0.35.3) (2026-10-22)


### Bug Fixes

* **maintain:** a reconciled store is not a stale one ([#573](https://github.com/FreePeak/LeanKG/issues/573)) ([b1d6385](https://github.com/FreePeak/LeanKG/commit/b1d63850167fea68ce8151a2a7012547a3e0a906))
* **maintain:** heal the inventory a reconcile left behind ([#574](https://github.com/FreePeak/LeanKG/issues/574)) ([f57211c](https://github.com/FreePeak/LeanKG/commit/f57211cfaedd0d07a62266501927899aed36d4d2))

### Miscellaneous Chores

* declare the 0.35.3 release version ([#575](https://github.com/FreePeak/LeanKG/issues/575)) ([0c6130e](https://github.com/FreePeak/LeanKG/commit/0c6130ec99e96b4a9d325285eeaaed777e516873))

## [0.35.2](https://github.com/FreePeak/LeanKG/compare/v0.35.1...v0.35.2) (2026-10-21)


### Bug Fixes

* **index:** a markdown heading stores its own text, not its descendants' ([#565](https://github.com/FreePeak/LeanKG/issues/565)) ([281c912](https://github.com/FreePeak/LeanKG/commit/281c91277f583e46206f02dec5f84786ff9ad037))
* **index:** reconcile the store with HEAD, and report head_sync ([#571](https://github.com/FreePeak/LeanKG/issues/571)) ([c78882d](https://github.com/FreePeak/LeanKG/commit/c78882df9d2ad3bd590be5cd5f89daa38d41e452))
* **maintain:** make the hourly pass do its job, and say what it did ([#566](https://github.com/FreePeak/LeanKG/issues/566)) ([719ec89](https://github.com/FreePeak/LeanKG/commit/719ec89d46564ed8f0c0d80768f09c0fcd0e74b6))
* **memory:** content identity, bank compaction, fleet memory sweep, MCP bank delete ([#564](https://github.com/FreePeak/LeanKG/issues/564)) ([7706ff0](https://github.com/FreePeak/LeanKG/commit/7706ff07ab343aa4e5acbe861385b61f0966c4e7))
* **portfolioreg:** an automatic registry prune, and a store whose index root moved is reported ([#568](https://github.com/FreePeak/LeanKG/issues/568)) ([60869ba](https://github.com/FreePeak/LeanKG/commit/60869ba8d0215b35e24b640a4ea2026f08a4a42f))
* **store:** give a new store a page that can hold three vectors ([#567](https://github.com/FreePeak/LeanKG/issues/567)) ([6ed9094](https://github.com/FreePeak/LeanKG/commit/6ed9094418142d5aed1fd72095b9685c8b139027))
* **telemetry:** sweep the ledger whatever the capture level, and let it shrink ([#570](https://github.com/FreePeak/LeanKG/issues/570)) ([9e264af](https://github.com/FreePeak/LeanKG/commit/9e264af5e7028fd4154ebcfb0784c02fb7592a56))

## [0.35.1](https://github.com/FreePeak/LeanKG/compare/v0.35.0...v0.35.1) (2026-10-21)


### Bug Fixes

* **ci:** test every push to main and require CI before a merge ([#553](https://github.com/FreePeak/LeanKG/issues/553)) ([2182576](https://github.com/FreePeak/LeanKG/commit/21825763d6c34a3ac27d71a3c8917a106001dae3))
* **cli:** metrics, dashboard and migrate refuse a project that has no store ([#556](https://github.com/FreePeak/LeanKG/issues/556)) ([6ba3b05](https://github.com/FreePeak/LeanKG/commit/6ba3b0552831701bef962688c0865ebe8cb7b9be))
* **dashboard:** give the dashboard verb one flag set ([#554](https://github.com/FreePeak/LeanKG/issues/554)) ([5f135f3](https://github.com/FreePeak/LeanKG/commit/5f135f3ecd74daf085d7226b8f09ebd95bf6734b))
* **projects:** a read must not rewrite the store it reads ([#560](https://github.com/FreePeak/LeanKG/issues/560)) ([db7a3bb](https://github.com/FreePeak/LeanKG/commit/db7a3bb2bd0460aa610be7e33691e79f5a76acdd))
* **serve:** pin the self-host scan root to the projects LeanKG owns ([#552](https://github.com/FreePeak/LeanKG/issues/552)) ([2032d3e](https://github.com/FreePeak/LeanKG/commit/2032d3e5d9cde0f8437c4686be3fc505efd1738c))
* **serve:** refuse a non-loopback bind with no auth token ([#558](https://github.com/FreePeak/LeanKG/issues/558)) ([9a0dd34](https://github.com/FreePeak/LeanKG/commit/9a0dd34ae1cfdf4e050c0bed0048a68bbe934ae7))
* **status:** derive healthy from the reads the payload publishes ([#555](https://github.com/FreePeak/LeanKG/issues/555)) ([7e3319a](https://github.com/FreePeak/LeanKG/commit/7e3319a4eb97d35e668cfc484d904f7303029745))
* **store:** read the model stamp on a pre-017 store, and name the read error ([#557](https://github.com/FreePeak/LeanKG/issues/557)) ([7b8c3dc](https://github.com/FreePeak/LeanKG/commit/7b8c3dcf0b438818538e15f689dfe5e216a0bf23))

## [0.35.0](https://github.com/FreePeak/LeanKG/compare/v0.34.0...v0.35.0) (2026-10-20)


### Features

* **cli:** add delete-annotation, the one annotation operation with no caller ([#492](https://github.com/FreePeak/LeanKG/issues/492)) ([b30b664](https://github.com/FreePeak/LeanKG/commit/b30b664838a802407fc35f23cb4adcef030d59f2))
* **cli:** make a team note readable (it was write-only) ([#508](https://github.com/FreePeak/LeanKG/issues/508)) ([9a72549](https://github.com/FreePeak/LeanKG/commit/9a72549c6023b43e37a4512a1bac1efbf8253d10))
* **connect:** add the xdev client (FR-ZCP-14 K9) ([#467](https://github.com/FreePeak/LeanKG/issues/467)) ([0898f35](https://github.com/FreePeak/LeanKG/commit/0898f357325a93aa31d1e3832a9d4028d1a266fa))
* **core:** args.weight is validated, applied, and not over-claimed ([#514](https://github.com/FreePeak/LeanKG/issues/514)) ([2bc33a4](https://github.com/FreePeak/LeanKG/commit/2bc33a4748dd599bc8cdf17052aed6b9dfc3b351))
* **core:** let a caller rank the population it asked for (args.scope) ([#484](https://github.com/FreePeak/LeanKG/issues/484)) ([a0a91d9](https://github.com/FreePeak/LeanKG/commit/a0a91d93512b2085069240b9bd9b02e3387c78b6))
* **core:** Noul L3 gate — skip rungSemantic when ontology confidence &lt; MinConfidence ([#429](https://github.com/FreePeak/LeanKG/issues/429)) ([4379a38](https://github.com/FreePeak/LeanKG/commit/4379a3826ea7728deafbeb0f005fe8c9f065362f))
* **dashboard:** v4.15 session telemetry, efficiency metrics and the web dashboard ([#458](https://github.com/FreePeak/LeanKG/issues/458)) ([a7f6d0e](https://github.com/FreePeak/LeanKG/commit/a7f6d0e69419c1fbcd3f1d526a46f6f43246565d))
* **embed:** EmbeddingGemma 2 catalog row, Matryoshka widths and a Hugging Face Job bulk path ([4e8af1a](https://github.com/FreePeak/LeanKG/commit/4e8af1a9bc22b81e112f63d8e036fe7ab8c30867))
* **embed:** EmbeddingGemma 2 catalog row, Matryoshka widths and a Hugging Face Job bulk path ([d5778dc](https://github.com/FreePeak/LeanKG/commit/d5778dc08dbf7444e7a65b2b4b33a201181c227a))
* **embed:** local sidecar now serves the pinned bge-small-en-v1.5 GGUF by default ([#428](https://github.com/FreePeak/LeanKG/issues/428)) ([2a661c8](https://github.com/FreePeak/LeanKG/commit/2a661c8b7fd811545210ea53d8e1026bc0c77d0d))
* **embed:** persist the text cap in the stamp and drop the silent 1000 fallback ([fb8aed3](https://github.com/FreePeak/LeanKG/commit/fb8aed3c4c7ffe4c24f95d3c537e7079b87269fb))
* **examples:** ship the reference memory hook, and the route it needs ([#474](https://github.com/FreePeak/LeanKG/issues/474)) ([07ab429](https://github.com/FreePeak/LeanKG/commit/07ab429aed142362dd0a30c5fcb791a857b2ba03))
* **index:** index HEAD git objects and gate the session hook ([5f209a3](https://github.com/FreePeak/LeanKG/commit/5f209a3e06ef862dffb1442c521efb55d88baf47))
* **index:** index HEAD git objects and gate the session hook ([dcc78e8](https://github.com/FreePeak/LeanKG/commit/dcc78e81d6e5f0ff310e76f66f48703bde5aea38))
* **judge:** Laya/System One judgment abstraction + convo classify path + use-case doc ([#434](https://github.com/FreePeak/LeanKG/issues/434)) ([4f9a0ec](https://github.com/FreePeak/LeanKG/commit/4f9a0ec1622a3676e5801252b830e529d6f616ab)), closes [#433](https://github.com/FreePeak/LeanKG/issues/433)
* **mcp:** advertise agent usage protocol ([#439](https://github.com/FreePeak/LeanKG/issues/439)) ([6264a28](https://github.com/FreePeak/LeanKG/commit/6264a280b1fb6fd7bbc2ba2bf5a437d3a22a21d8))
* **memory:** first-class tags on session_retain (K2) ([#472](https://github.com/FreePeak/LeanKG/issues/472)) ([70d6f0e](https://github.com/FreePeak/LeanKG/commit/70d6f0e2e5158c7c8832a8b4a1eb133c405deca7))
* **memory:** name what the injection budget hid (FR-SMA-06, marker half) ([#489](https://github.com/FreePeak/LeanKG/issues/489)) ([3f311d6](https://github.com/FreePeak/LeanKG/commit/3f311d61728b26870ea3dae65532e90028cef68b))
* **memory:** redact secrets in memory writes (FR-SMA-06, redaction half) ([#487](https://github.com/FreePeak/LeanKG/issues/487)) ([e85b529](https://github.com/FreePeak/LeanKG/commit/e85b5293b93aca665bc8154bcf459d180fba150b))
* **memory:** report which rows an inject block actually placed ([#476](https://github.com/FreePeak/LeanKG/issues/476)) ([60ec7c8](https://github.com/FreePeak/LeanKG/commit/60ec7c8337becf7bff3c02fb63b74f990c418170))
* **memory:** serve as a first-class memory backend service (FR-ZCP-14) ([#427](https://github.com/FreePeak/LeanKG/issues/427)) ([9f99524](https://github.com/FreePeak/LeanKG/commit/9f995241934cb0c7af6de5f719bb7028b96ea61a))
* **rest:** add /api/v1/mcp/auto-config endpoint for session-scoped auto-init (FR-ZCP-14) ([f907cea](https://github.com/FreePeak/LeanKG/commit/f907cea1d9f8d7894107741b8f61ce1643609f0d))
* **rest:** mount auto-config endpoint on served project's mux ([#429](https://github.com/FreePeak/LeanKG/issues/429)) ([dc3af3a](https://github.com/FreePeak/LeanKG/commit/dc3af3a2d181b8b203c673e0e7f759851388481a))
* **retrieval:** v4.14 — confine file access, fused semantic search, honest budgets, ranked memory recall ([#452](https://github.com/FreePeak/LeanKG/issues/452)) ([1a75511](https://github.com/FreePeak/LeanKG/commit/1a75511c824511c62ca00480a2ff38c80882ac1c))
* **session:** make a recorded lesson readable (it was write-only) ([#507](https://github.com/FreePeak/LeanKG/issues/507)) ([038cd29](https://github.com/FreePeak/LeanKG/commit/038cd29eb5be677fc389099a74f65b8db23c61ff))
* **session:** make a recorded reflection recallable (K5 honest reflect) ([#470](https://github.com/FreePeak/LeanKG/issues/470)) ([c370a87](https://github.com/FreePeak/LeanKG/commit/c370a87eb2d7c44957071f8b51cd5e85c3886d95))
* **storage:** the store reclaims itself on a schedule, across the fleet ([#541](https://github.com/FreePeak/LeanKG/issues/541)) ([50fa4fd](https://github.com/FreePeak/LeanKG/commit/50fa4fdcd6e69223f05c507fe40106999b86d145))
* **store:** fuse the element's name into the L3 rung (the [#449](https://github.com/FreePeak/LeanKG/issues/449) name arm) ([#481](https://github.com/FreePeak/LeanKG/issues/481)) ([d0771b7](https://github.com/FreePeak/LeanKG/commit/d0771b7f638c3391c34ab8f5f34666dd475a17d8))
* **store:** make project directory optional via config/env DB path ([#430](https://github.com/FreePeak/LeanKG/issues/430)) ([f63397d](https://github.com/FreePeak/LeanKG/commit/f63397dcf0e5b62efcf2bc5282d1b165df7015b8))
* **store:** the name arm fires on prose, at a measured rarity bound ([#515](https://github.com/FreePeak/LeanKG/issues/515)) ([cedfdfc](https://github.com/FreePeak/LeanKG/commit/cedfdfcb0a87a312a4b68609ce52a3eda64ff221))
* **telemetry:** reload consent on SIGHUP, including the case the design missed ([#475](https://github.com/FreePeak/LeanKG/issues/475)) ([32d5cd1](https://github.com/FreePeak/LeanKG/commit/32d5cd190f66acfbce80438395a274d0a81eeebd))
* **telemetry:** show how much of the ledger is attributable, and why the rest is not ([#477](https://github.com/FreePeak/LeanKG/issues/477)) ([9640afa](https://github.com/FreePeak/LeanKG/commit/9640afae32d80e4be6b9443bb64b78a33e9254b6))


### Bug Fixes

* **bench:** honest retrieval bench with grep baselines and robust runs ([#533](https://github.com/FreePeak/LeanKG/issues/533)) ([5b3ef75](https://github.com/FreePeak/LeanKG/commit/5b3ef75211783475d2d317ed0ee9bce7e3461e22))
* **bench:** the vector benchmark must own the elements it hydrates ([#456](https://github.com/FreePeak/LeanKG/issues/456)) ([01b0520](https://github.com/FreePeak/LeanKG/commit/01b052072da7dff7cde5b3e6a4f24cea85d40794))
* **ci:** let a contended runner widen the two external-binary budgets ([#488](https://github.com/FreePeak/LeanKG/issues/488)) ([7a594b3](https://github.com/FreePeak/LeanKG/commit/7a594b3fe696cf011468d3bd364cf2f988639d7e))
* **ci:** one runner slot stops queueing runs behind itself ([#530](https://github.com/FreePeak/LeanKG/issues/530)) ([2114755](https://github.com/FreePeak/LeanKG/commit/2114755bc881180a8079be63bef7f4e89dac45dc))
* **ci:** stop pgvector after the dual-engine gate ([#529](https://github.com/FreePeak/LeanKG/issues/529)) ([c2ca948](https://github.com/FreePeak/LeanKG/commit/c2ca9485d9448339635a28d7b0e3f8448d26572c))
* **cli:** a search-annotations miss now says what search actually matches ([#493](https://github.com/FreePeak/LeanKG/issues/493)) ([1ac67ba](https://github.com/FreePeak/LeanKG/commit/1ac67ba6b2412bcc7d1aaf2b80459d79233f73d1))
* **cli:** annotate and link refuse an element the index does not have ([#510](https://github.com/FreePeak/LeanKG/issues/510)) ([2fab674](https://github.com/FreePeak/LeanKG/commit/2fab6740717694eed554118e9dac7f8b8c01518f))
* **cli:** doctor says "not indexed", not the syscall that noticed ([#512](https://github.com/FreePeak/LeanKG/issues/512)) ([4833670](https://github.com/FreePeak/LeanKG/commit/4833670b2616540b58f9e1493aedb3351f9fe7f8))
* **connect:** a client writer can no longer emit a stale ?project= URL ([#498](https://github.com/FreePeak/LeanKG/issues/498)) ([0ee018a](https://github.com/FreePeak/LeanKG/commit/0ee018a1ad23d0a07fc923585f48e2b4fce909fe))
* **connect:** write only the autoStart keys xdev defines, plus pidFile ([#468](https://github.com/FreePeak/LeanKG/issues/468)) ([43e217d](https://github.com/FreePeak/LeanKG/commit/43e217da42b3456d1c8ed0244a915f9c894ca1c8))
* **convo:** remove the Laya/Jev judge integration ([918e4f0](https://github.com/FreePeak/LeanKG/commit/918e4f0a448e0de5c1f62b3ba2bb29fae709f133))
* **convo:** remove the Laya/Jev judge integration ([9d64f45](https://github.com/FreePeak/LeanKG/commit/9d64f455a13dd424a3ff0bd1068ebf895f33f8d3))
* **core:** a lesson from the schema's own field is no longer empty ([#509](https://github.com/FreePeak/LeanKG/issues/509)) ([a588d0d](https://github.com/FreePeak/LeanKG/commit/a588d0d1e9aac9221606570e3185521b592fa239))
* **core:** an empty ontology match set says why it is empty ([#511](https://github.com/FreePeak/LeanKG/issues/511)) ([28821b5](https://github.com/FreePeak/LeanKG/commit/28821b5206fa4d08148db22c03f12b847e64a841))
* **core:** name the memory read commands, and accept the search term in either place ([#471](https://github.com/FreePeak/LeanKG/issues/471)) ([846ef6c](https://github.com/FreePeak/LeanKG/commit/846ef6c804e7f3d76e2331b2c463e86057cc53a6))
* **core:** resolve bare names for graph verbs; unlock dead-token REST ([#448](https://github.com/FreePeak/LeanKG/issues/448)) ([fdd45e7](https://github.com/FreePeak/LeanKG/commit/fdd45e7e12a275d492346bdea756ae7f60d2b3b9))
* **dashboard:** keep the failure reason verbatim on the failures page ([#462](https://github.com/FreePeak/LeanKG/issues/462)) ([bc1d92d](https://github.com/FreePeak/LeanKG/commit/bc1d92d31ca5dbb579143fb5007812fe5d72d2c6))
* **dashboard:** re-stamp the embedded dashboard after the dependency bumps ([#540](https://github.com/FreePeak/LeanKG/issues/540)) ([2076966](https://github.com/FreePeak/LeanKG/commit/20769669be4ae9b19bd79202ccc87141998bd7f0))
* **embed:** a provider label alone no longer blocks a run or clears vectors ([#536](https://github.com/FreePeak/LeanKG/issues/536)) ([277dbe1](https://github.com/FreePeak/LeanKG/commit/277dbe1ccc11371d677cefadb354b23489b7b253))
* **embed:** adopt a running sidecar instead of spawning into a busy port ([#450](https://github.com/FreePeak/LeanKG/issues/450)) ([d83763e](https://github.com/FreePeak/LeanKG/commit/d83763e7d678b728be8970ce34960bb160dc7a7f))
* **embed:** treat Provider as transport label in ModelStamp identity ([#532](https://github.com/FreePeak/LeanKG/issues/532)) ([5d85821](https://github.com/FreePeak/LeanKG/commit/5d8582192d401be2450985e309b56d5afe34a0b2))
* **errs:** stop the error-code audit from scanning sibling worktrees ([#465](https://github.com/FreePeak/LeanKG/issues/465)) ([fb56c44](https://github.com/FreePeak/LeanKG/commit/fb56c44cb6a2268390765c4d0abfae5aff55f9f6))
* **index:** bump extractor version so the TS function fix re-extracts ([#534](https://github.com/FreePeak/LeanKG/issues/534)) ([3755db1](https://github.com/FreePeak/LeanKG/commit/3755db1870c81bbca161cf2587fa260354961161))
* **index:** the retrieval label set is guarded, and the tstree Go tier keeps its types and owners ([#548](https://github.com/FreePeak/LeanKG/issues/548)) ([f5a7364](https://github.com/FreePeak/LeanKG/commit/f5a73641e83bbb2748950b6d1690e5ce873a4b06))
* **index:** word boundary after TS/JS function keyword ([#531](https://github.com/FreePeak/LeanKG/issues/531)) ([72e537d](https://github.com/FreePeak/LeanKG/commit/72e537d579706421829c20a0b57e8f652b251483))
* **install:** repair the source installer and make the documented install deliver memory ([#442](https://github.com/FreePeak/LeanKG/issues/442)) ([c95663b](https://github.com/FreePeak/LeanKG/commit/c95663b2cd1998f4295ebda02ef70afc3b5b8b26))
* **lsp:** the handshake gets its own budget, and the first failure its reason ([#523](https://github.com/FreePeak/LeanKG/issues/523)) ([478fa8e](https://github.com/FreePeak/LeanKG/commit/478fa8e077beee90b1ac575637a34fa09c690ae5))
* **maintain:** a pass that grew the store says it grew, not that it reclaimed -4096 bytes ([#549](https://github.com/FreePeak/LeanKG/issues/549)) ([a5c40fe](https://github.com/FreePeak/LeanKG/commit/a5c40fe114e842077103c416225606422dc605f4))
* **mcp:** a routed multi-project handler no longer re-asks for the project ([#501](https://github.com/FreePeak/LeanKG/issues/501)) ([7828694](https://github.com/FreePeak/LeanKG/commit/78286946e14df90279c37724d4dd1b251a26c842))
* **mcp:** fail closed when a multi-project server gets no `project` ([#480](https://github.com/FreePeak/LeanKG/issues/480)) ([7e9d0bd](https://github.com/FreePeak/LeanKG/commit/7e9d0bda5a88a471b0d4a88d3f57569e67217dfa))
* **mcp:** serve protocol 2026-07-28 over streamable HTTP ([#440](https://github.com/FreePeak/LeanKG/issues/440)) ([e7955db](https://github.com/FreePeak/LeanKG/commit/e7955dbb7e73aaa3679588719e9ddf5f37283dc6))
* **mcp:** teach agents memory retain/recall and empty-hit recovery ([#444](https://github.com/FreePeak/LeanKG/issues/444)) ([e92b052](https://github.com/FreePeak/LeanKG/commit/e92b0520fc5cb85c827a4ece397533f2bbebefdb))
* **mcp:** the multi-project MCP surface says which project to name ([#537](https://github.com/FreePeak/LeanKG/issues/537)) ([938c53a](https://github.com/FreePeak/LeanKG/commit/938c53a8d09b143a2ad8c6095cb8bcd567feb8e7))
* **memory:** break recall ties toward the newer row (K7 recall ranking) ([#479](https://github.com/FreePeak/LeanKG/issues/479)) ([2fc91d5](https://github.com/FreePeak/LeanKG/commit/2fc91d55ddc47d02397690efab00ee64c10ed15c))
* **memory:** hindsight-compat follows Hindsight tags_match and document upsert/delete ([#451](https://github.com/FreePeak/LeanKG/issues/451)) ([8ceda9b](https://github.com/FreePeak/LeanKG/commit/8ceda9bfcb72361491180d92a7f292cdc92caa9a))
* **memory:** honour the advertised flat shape on memory curation writes ([#443](https://github.com/FreePeak/LeanKG/issues/443)) ([6a0a133](https://github.com/FreePeak/LeanKG/commit/6a0a133e5ab88d36ae2446bcda1a73f623373764))
* **obsidian:** avoid EEXIST when symbol notes nest under source paths ([#445](https://github.com/FreePeak/LeanKG/issues/445)) ([d89adc5](https://github.com/FreePeak/LeanKG/commit/d89adc51e62602135ea656f6b2ce142f60e2886c))
* **portfolio:** reclaim gone registry rows — rebased superset of [#504](https://github.com/FreePeak/LeanKG/issues/504), plus two postgres-registry fixes ([#528](https://github.com/FreePeak/LeanKG/issues/528)) ([4fbf13a](https://github.com/FreePeak/LeanKG/commit/4fbf13a5d59ec590a58d723d1719d2e64055d820))
* **projects:** an unknown project name no longer answers from the cwd's project ([#538](https://github.com/FreePeak/LeanKG/issues/538)) ([ab71708](https://github.com/FreePeak/LeanKG/commit/ab7170811dc6a6d4bb5f818b32a6df64fe550fae))
* **repo:** drop a private retrieval corpus from the public tree ([1e84b9a](https://github.com/FreePeak/LeanKG/commit/1e84b9a72e4c86299305874ffa67f46b01574dbe))
* **repo:** drop a private retrieval corpus from the public tree ([ede0363](https://github.com/FreePeak/LeanKG/commit/ede0363782e9c307a8e995f1e638dfe05f985223))
* **rest:** fail closed when auto-config's cwd is another project (FR-ZCP-01 c3) ([#490](https://github.com/FreePeak/LeanKG/issues/490)) ([59dd5d5](https://github.com/FreePeak/LeanKG/commit/59dd5d50d4103affec52d3eb275e4ef1f3d63281))
* **rest:** make ?project= actually reach auto-config, so [#490](https://github.com/FreePeak/LeanKG/issues/490)'s advice is true ([#491](https://github.com/FreePeak/LeanKG/issues/491)) ([8b36987](https://github.com/FreePeak/LeanKG/commit/8b36987c9f71087f8ab1d5b0dd9ddea8b986f2f3))
* **retrieval:** weight the vector arm 3:1 over lexical by default ([#535](https://github.com/FreePeak/LeanKG/issues/535)) ([5f9b7c7](https://github.com/FreePeak/LeanKG/commit/5f9b7c7dc5c724a9ddd37324db8a0c00e0d3a6a9))
* **rpc:** make the second wire's refusal name the caller's value ([#483](https://github.com/FreePeak/LeanKG/issues/483)) ([113c975](https://github.com/FreePeak/LeanKG/commit/113c9753b3007b4859bd7eed69e73a074650be37))
* **rpc:** MemoryRead answers the same vocabulary as MCP and the CLI ([#494](https://github.com/FreePeak/LeanKG/issues/494)) ([3f1c0d8](https://github.com/FreePeak/LeanKG/commit/3f1c0d8038def753408732635e01adc9b94e1edd))
* **serve:** mount the auto-config endpoint and give ConnectRPC a /health ([#463](https://github.com/FreePeak/LeanKG/issues/463)) ([8c1041d](https://github.com/FreePeak/LeanKG/commit/8c1041d73195dce127ec099fa6b139a46a529238))
* **storage:** reclaim the disk space the engine was silently keeping ([#446](https://github.com/FreePeak/LeanKG/issues/446)) ([0d0d923](https://github.com/FreePeak/LeanKG/commit/0d0d923de6944b95aa212e1ff8c369d0ca74bbe8))
* **store:** one place resolves the standalone path, so every verb sees the same store ([#482](https://github.com/FreePeak/LeanKG/issues/482)) ([658cda9](https://github.com/FreePeak/LeanKG/commit/658cda9087b6989ef1e2a859768119bf876036a9))


### Miscellaneous Chores

* declare the 0.35.0 release version ([db3e8ce](https://github.com/FreePeak/LeanKG/commit/db3e8ceb518d91c297c46ee151ef3497823bb6d5))

## [Unreleased]

### Features

* **index:** for a git repository root, `leankg index <dir>` reads the HEAD commit's git objects (`git ls-tree` / `git cat-file --batch`) instead of walking the filesystem; uncommitted, untracked, ignored, symlinked and submodule/nested-repo files are not indexed, and change detection compares git blob IDs so an unchanged rerun reads no file content. Directories without their own `.git` or with no commits keep the filesystem walk.
* **index:** `leankg index` runs the incremental embed after indexing; `--no-embed` skips it. Embed failure is reported and skipped, not fatal.
* **index:** `--hook` agent mode (used by the SessionStart hook) exits 0 without indexing when the HEAD tree exceeds `LEANKG_HOOK_MAX_FILES` (default 10000; prints the manual `leankg index <dir>` to run instead), or when another index of the store is running. A directory without its own `.git` or with no commits is scanned from the filesystem, hook mode included. Hook embedding attaches only to a running local provider and never spawns a sidecar or calls a remote provider. Hook embedding also skips, printing the manual `leankg index <dir>` to run instead, when more than `LEANKG_HOOK_MAX_EMBED` (default 500) elements need vectors; manual runs ignore the limit.
* **writer:** for a git-backed store, a new commit triggers a reindex; saving a file without committing does not change the graph.
* **embed:** spawn path for `LEANKG_EMBED_PROVIDER=local` serves the pinned bge-small-en-v1.5 GGUF by default (`internal/embed/sidecar.go`): `-m ~/.leankg/models/bge-small-en-v1.5-f16.gguf --embeddings` when the file exists, otherwise `-hf CompendiumLabs/bge-small-en-v1.5-gguf:f16` which self-downloads into the llama.cpp cache on first use; the not-found error names the download step. `leankg-embed run/full/export/import/status` and `leankg serve --embed-provider local` work out of the box with no hand-written `LEANKG_EMBED_SIDECAR_ARGS`.

* **embed:** `embeddinggemma-2` catalog row (google/embeddinggemma-2 @ `914f7f8`, 768-d, document and query prefixes) for a llama.cpp sidecar serving the BF16 GGUF (`ggml-org/embeddinggemma-2-GGUF`, llama.cpp >= b11454); `.env.example` documents every embed and HF variable; README gains "Embedding providers" and "EmbeddingGemma 2 with a Hugging Face Storage Bucket".
* **embed:** `LEANKG_EMBED_DIMS` truncates a catalogued model to its Matryoshka widths (512, 256 or 128 for `embeddinggemma-2`), re-normalized to unit length (`internal/embed/matryoshka.go`).
* **scripts:** `scripts/hf-embed.sh` runs the EmbeddingGemma 2 bulk embed on a Hugging Face Job (export, upload to a bucket, `hf jobs uv run scripts/hf_embed_job.py`, download, import; `--dry-run`, `--yes`, `--limit N`, `--keep`). Cost guards: every run prints an estimate and a worst case (job timeout x hourly price); a run is refused without `--yes`, when the worst case exceeds `LEANKG_HF_MAX_USD` (default 0.50), or when the estimate exceeds the timeout.

### Changes

* **install:** the generated `--register-cwd` SessionStart hook is async, uses matcher `startup|resume`, and runs `leankg index --hook "$CLAUDE_PROJECT_DIR"`; re-running install replaces a previously generated `index "$CLAUDE_PROJECT_DIR"` entry instead of adding a second one.
* **embed:** a catalogued model with an unsupported `LEANKG_EMBED_DIMS` now fails at construction; only its native width or a Matryoshka width is accepted.
* **embed:** a permanent endpoint configuration error (HTTP 404/405, HTTP 401/403, or a 200 reply that is not an OpenAI embeddings object, such as llama-server's native top-level array when `LEANKG_EMBED_BASE_URL` lacks `/v1`) stops the run after the first request with `ErrEndpointConfig`, naming the URL called and the fix. It is no longer retried or shrunk item by item, and the run writes no vectors; error text redacts the API key.
* **embed:** `leankg-embed import` stamps the collection from the `LEANKG_EMBED_*` environment (model, revision, distance, width, prefixes). `--model`, `--revision`, `--dims` and `--distance` are optional overrides and must agree with it. `export` takes `--model` (required), which must agree with the same environment.
* **embed:** an unpinned local sidecar needs `LEANKG_EMBED_REVISION` for `import` and `export`, because the revision cannot be read from a running sidecar.
* **embed:** `export` refuses a local sidecar that reports no `n_ctx` on `/props`, since the live text cap is then unknown.
* **scripts:** `scripts/embed_batch.py` is removed; use `scripts/hf-embed.sh` and `scripts/hf_embed_job.py`.

## [0.34.0](https://github.com/FreePeak/LeanKG/compare/v0.33.0...v0.34.0) (2026-09-14)


### Features

* **memory:** hindsight-wire compat mount on the REST surface ([#414](https://github.com/FreePeak/LeanKG/issues/414)) ([#423](https://github.com/FreePeak/LeanKG/issues/423)) ([366d0ab](https://github.com/FreePeak/LeanKG/commit/366d0ab4590bbf75eccbc536688faaf9f605f5ad))


### Bug Fixes

* **docker:** name the demo-stage COPY destinations so the grammar exclusion works ([#419](https://github.com/FreePeak/LeanKG/issues/419)) ([#421](https://github.com/FreePeak/LeanKG/issues/421)) ([2a75cb9](https://github.com/FreePeak/LeanKG/commit/2a75cb9d38539e4e3f493798f28b46aa236967a5))

## [0.33.0](https://github.com/FreePeak/LeanKG/compare/v0.32.1...v0.33.0) (2026-09-14)


### Miscellaneous Chores

* declare the module-root release version ([#417](https://github.com/FreePeak/LeanKG/issues/417)) ([06e112b](https://github.com/FreePeak/LeanKG/commit/06e112b3fa2fbd7b611f36b429f2e0522ed67dd4))

## [0.32.1](https://github.com/FreePeak/LeanKG/compare/v0.32.0...v0.32.1) (2026-09-14)


### Bug Fixes

* **store,gc:** gc reclaims orphaned embedding vectors too (closes [#411](https://github.com/FreePeak/LeanKG/issues/411)) ([#412](https://github.com/FreePeak/LeanKG/issues/412)) ([8403e41](https://github.com/FreePeak/LeanKG/commit/8403e41604b5177a047dd73f6f1c741726fbea07))

## [0.32.0](https://github.com/FreePeak/LeanKG/compare/v0.31.3...v0.32.0) (2026-09-14)


### Features

* ship the public surface — graph-K brand mark, published Go module, container deploy, README badges ([#392](https://github.com/FreePeak/LeanKG/issues/392)) ([5478eb4](https://github.com/FreePeak/LeanKG/commit/5478eb4fc543dcbacd9385bd448eb005ff3abf6a))


### Bug Fixes

* **ci:** make the workflow_dispatch re-publish path actually run ([#395](https://github.com/FreePeak/LeanKG/issues/395)) ([6de959b](https://github.com/FreePeak/LeanKG/commit/6de959b3d4ad807d8b33ba6023558b13025b905e))
* **doctor,portfolio:** truthful classifications on every surface; inventory refresh on every writer ([#409](https://github.com/FreePeak/LeanKG/issues/409)) ([48dd5b3](https://github.com/FreePeak/LeanKG/commit/48dd5b39a57c16e0ecfc93d1cfd1658f98d0b312))
* **embed:** shrink over-context items; honour the positional project dir (self-host loop, wave two) ([#405](https://github.com/FreePeak/LeanKG/issues/405)) ([85f09f8](https://github.com/FreePeak/LeanKG/commit/85f09f8dd368304780be04bb4c404a82e61e3d00))
* **engine:** first dogfood wave from the live self-host - embed budget, poison-item fallback, leankg gc, held-lock probe; docs(prd): v4.11.2 ([#401](https://github.com/FreePeak/LeanKG/issues/401)) ([753049e](https://github.com/FreePeak/LeanKG/commit/753049e339345ed910ae5ba70f3f54b2f82aafe0))

## [0.31.3](https://github.com/FreePeak/LeanKG/compare/v0.31.2...v0.31.3) (2026-09-14)


### Bug Fixes

* **ci:** assert the four tarballs landed, and never move `latest` backwards ([#387](https://github.com/FreePeak/LeanKG/issues/387)) ([69e25b2](https://github.com/FreePeak/LeanKG/commit/69e25b221e1d260609f450114dc51ea02ee597b9))
* **ci:** read the release version straight from plan, dropping the resolver hop ([#386](https://github.com/FreePeak/LeanKG/issues/386)) ([f3a832f](https://github.com/FreePeak/LeanKG/commit/f3a832f38b1da47a08238f6f09b856c0e36d175f))

## [0.31.2](https://github.com/FreePeak/LeanKG/compare/v0.31.1...v0.31.2) (2026-09-14)


### Bug Fixes

* **ci:** resolve the release version by value, not by event name ([#384](https://github.com/FreePeak/LeanKG/issues/384)) ([1da823e](https://github.com/FreePeak/LeanKG/commit/1da823ef2422ccfa839dd7d743642b8ee0e95bed))

## [0.31.1](https://github.com/FreePeak/LeanKG/compare/v0.31.0...v0.31.1) (2026-09-14)


### Bug Fixes

* **ci:** read release-please v4 outputs by their real names ([#382](https://github.com/FreePeak/LeanKG/issues/382)) ([a1e1bf7](https://github.com/FreePeak/LeanKG/commit/a1e1bf7b3e71e23b8970c59c0eac4e58a572d2f6))

## [0.31.0](https://github.com/FreePeak/LeanKG/compare/v0.30.0...v0.31.0) (2026-09-14)


### ⚠ BREAKING CHANGES

* **go:** full Rust → Go rewrite — parity engine, dual-backend, Rust removed ([#370](https://github.com/FreePeak/LeanKG/issues/370))

### Features

* **bench:** FR-ZCP-08 cross-tool harness hardening ([#366](https://github.com/FreePeak/LeanKG/issues/366)) ([9d0d1a2](https://github.com/FreePeak/LeanKG/commit/9d0d1a2a5d51268eceb7191284c3a994b2d672b6))
* **connect:** per-client SessionStart hook + FR-ZCP-04 docs sync ([#364](https://github.com/FreePeak/LeanKG/issues/364)) ([8e1f4c0](https://github.com/FreePeak/LeanKG/commit/8e1f4c0e66736ce2542d86e7c1846c39cc6dc548))
* FR-ZCP-04 install --target opencode/omp + --register-cwd ([#361](https://github.com/FreePeak/LeanKG/issues/361)) ([815221e](https://github.com/FreePeak/LeanKG/commit/815221eb70ac732da49c8820994272a02cbe6660))
* FR-ZCP-04 install --target opencode/omp + --register-cwd ([#363](https://github.com/FreePeak/LeanKG/issues/363)) ([d4dfde2](https://github.com/FreePeak/LeanKG/commit/d4dfde2ea05867c5ac6fa5ac2c0905547a86bc7a))
* **go:** full Rust → Go rewrite — parity engine, dual-backend, Rust removed ([#370](https://github.com/FreePeak/LeanKG/issues/370)) ([7a8f9a4](https://github.com/FreePeak/LeanKG/commit/7a8f9a4f0532cae43c62618f54072c9bdbbbf011))


### Bug Fixes

* **bench:** judge-segmented quality medians + durable aggregate selftest ([#367](https://github.com/FreePeak/LeanKG/issues/367)) ([659df1e](https://github.com/FreePeak/LeanKG/commit/659df1ee50f0ea94e29291e2a5055918841b636e))
* **ci:** single-run release pipeline + update-path comment/dedup sync ([#378](https://github.com/FreePeak/LeanKG/issues/378)) ([e3bf713](https://github.com/FreePeak/LeanKG/commit/e3bf7132abf8d4119a10c6a3cc6db26e93d9c2fd))
