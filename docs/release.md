# Release Process

1. Ensure CI passes on `main`.
2. Verify backend tests, frontend tests/build, Android build and Linux cross-builds.
3. Test actual Android ↔ Linux and Android ↔ Android transfers on devices.
4. Configure Android signing secrets only when a signed release is required:
   - `ZENTFLOW_KEYSTORE_PATH`
   - `ZENTFLOW_KEYSTORE_PASSWORD`
   - `ZENTFLOW_KEY_ALIAS`
   - `ZENTFLOW_KEY_PASSWORD`
5. Create and push a version tag such as `v2.0.0`.
6. Inspect the draft GitHub Release and verify every artifact and checksum before publishing it.

The release workflow creates a draft/pre-release. Do not publish a stable release until Android engine lifecycle and real-device transfer acceptance tests pass.