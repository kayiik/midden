# Release signing

Binary signing is opt-in. A signing profile is a regular JSON file at most
64 KiB and follows `midden.signing/v1`. It contains signer argv and the
identity Midden should verify; it must not contain secret values.

```sh
python -B scripts/build-release.py \
  --out OUT \
  --signing-profile PATH \
  --signing-evidence EVIDENCE
```

Signing and verification happen before hash publication. The build refuses
signing without native matching-platform verification:

- Windows uses Authenticode status and signer thumbprint.
- macOS uses `codesign --verify --strict` and TeamIdentifier.
- Linux signing is not claimed; this lane requires the native Windows or macOS
  machine and identity separately.

No signing claim is valid without the native verification record.
