# Changelog

# [3.7.0](https://github.com/d0whc3r/node-gdrive/compare/v3.6.0...v3.7.0) (2026-11-26)


### Features

* add curl installer and --update self-updater ([675f3c5](https://github.com/d0whc3r/node-gdrive/commit/675f3c58ba1735974d7b3eaecabbe98e97e2fa1b))

# [3.6.0](https://github.com/d0whc3r/node-gdrive/compare/v3.5.1...v3.6.0) (2026-11-26)


### Features

* add native database backup providers for PostgreSQL, MySQL/MariaDB, MongoDB, and SQLite ([b624896](https://github.com/d0whc3r/node-gdrive/commit/b62489674517b841639275acbc77ab02013df612))

## [4.0.1](https://github.com/d0whc3r/node-gdrive/compare/v4.0.0...v4.0.1) (2026-12-05)


### Bug Fixes

* **ci:** smoke-test the Docker image before publish and build the release tag on manual runs ([dfa32e6](https://github.com/d0whc3r/node-gdrive/commit/dfa32e622210277fff47c14d326706be71469a61))
* **deps:** update golang.org/x/crypto to v0.60.0 and go-sqlite3 to v0.38.2 ([964264b](https://github.com/d0whc3r/node-gdrive/commit/964264bd097913b6b94a8bb13991076180c5d372))
* **deps:** update module github.com/cenkalti/backoff/v5 to v7 ([ba78844](https://github.com/d0whc3r/node-gdrive/commit/ba78844a973a4ee361f3bc5b16b4b307be1d7069))
* **deps:** update module github.com/cenkalti/backoff/v5 to v7 ([43a595a](https://github.com/d0whc3r/node-gdrive/commit/43a595a6cca56c75788c22931c5dc84fe301bb12))
* **test:** skip destructive Drive integration test unless CI or DELETE_ALL_FILES is set ([8a566c9](https://github.com/d0whc3r/node-gdrive/commit/8a566c905e7f7afd79c6b324eae3976e4e1d2434))

## [4.0.0](https://github.com/d0whc3r/node-gdrive/compare/v3.7.0...v4.0.0) (2026-11-29)


### ⚠ BREAKING CHANGES

* Drops the Node.js runtime, TypeScript/npm library exports, and npm package publishing. Distributes static Go binaries (linux/macos/windows x64+arm64) and multi-arch Docker images (d0whc3r/gdrive).

### Features

* rewrite node-gdrive in Go ([99b2545](https://github.com/d0whc3r/node-gdrive/commit/99b2545076108b6bff1199170ce3fa2680a5b9ee))


### Bug Fixes

* **deps:** replace modernc.org/sqlite with MIT-licensed ncruces/go-sqlite3 to resolve FOSSA license flags ([61b7b93](https://github.com/d0whc3r/node-gdrive/commit/61b7b932aef4a8580609a5b98e70fa8010992298))
* harden edge cases, add buildinfo version fallback, Makefile, and expand test coverage ([ca7ac3d](https://github.com/d0whc3r/node-gdrive/commit/ca7ac3d0a4988a55acc545545cb18f3d75e03e15))

## [3.5.1](https://github.com/d0whc3r/node-gdrive/compare/v3.5.0...v3.5.1) (2026-11-26)


### Bug Fixes

* resolve SonarQube issues and add Docker Hub publishing ([0dd252a](https://github.com/d0whc3r/node-gdrive/commit/0dd252a828204239954eeb79c095e1ded4ab257d))

# [3.5.0](https://github.com/d0whc3r/node-gdrive/compare/v3.4.1...v3.5.0) (2026-11-25)


### Bug Fixes

* **ci:** create secrets directory before writing test credentials ([1b83888](https://github.com/d0whc3r/node-gdrive/commit/1b838888fe8cf8843739ebc84a64747ca292df9e))
* **ci:** remove legacy postversion script breaking semantic-release ([d8cb0f9](https://github.com/d0whc3r/node-gdrive/commit/d8cb0f9f3e86de0e8ae36748494770d6c752b27e))
* deduplicate concurrent folder creation in uploadFiles ([337950d](https://github.com/d0whc3r/node-gdrive/commit/337950d4cab5df9b49c17229770b0acb7a4f9594))
* update dependencies ([0601937](https://github.com/d0whc3r/node-gdrive/commit/0601937cc3b5f4bb9b5260abf8a0ae6645e78870))


### Features

* harden security, use @googleapis/drive, add encryption & tests ([a72c1d5](https://github.com/d0whc3r/node-gdrive/commit/a72c1d51a1b4fce8b60f5f87b5ae8c05bed17400))

## [3.4.1](https://github.com/d0whc3r/node-gdrive/compare/v3.4.0...v3.4.1) (2020-07-17)

### Bug Fixes

- **build:** use es2015 for build output ([f4614b6](https://github.com/d0whc3r/node-gdrive/commit/f4614b6a0cc2bb58d7faa6bbd91379f8c120d7d8)), closes [#306](https://github.com/d0whc3r/node-gdrive/issues/306)
- **deps:** update dependecies ([7b9ba4c](https://github.com/d0whc3r/node-gdrive/commit/7b9ba4c32fce166b04465fee53235869e370e6a7))
- docker copy files ([cc87f3b](https://github.com/d0whc3r/node-gdrive/commit/cc87f3bc978994fe939be03c5e4343c2c3d87f5e))
- docker copy files ([76067d4](https://github.com/d0whc3r/node-gdrive/commit/76067d4c5379025c9fa49742390e080403391183))
- update relase config ([205d4db](https://github.com/d0whc3r/node-gdrive/commit/205d4db62fe0ef7067351a47d5d1686ec7313af0))
