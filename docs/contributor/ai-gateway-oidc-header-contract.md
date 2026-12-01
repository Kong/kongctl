# AI Gateway OIDC upstream header contract investigation

Tracking: [#2893](https://github.com/Kong/kongctl/issues/2893).
Original fix: [#2765](https://github.com/Kong/kongctl/issues/2765) and
[#2766](https://github.com/Kong/kongctl/pull/2766).

## Verified control-plane observations

On December 1, 2026 (UTC), direct HTTP probes against Konnect `.com` in US
bypassed the SDK. Requests used `testdata/config.yaml` from the
`ai-gateway/auth-strategy-config-presence` scenario, including
`hide_credentials: true`. Temporary strategies were created under
the scenario gateway and deleted after each probe. No organization reset was
performed. Only nonsecret configuration values are reported here.

| Operation | Request header field | Response header field |
| --- | --- | --- |
| POST | omitted | `authorization:bearer` |
| POST | null | `authorization:bearer` |
| POST | `x-oidc-probe:bearer` | `x-oidc-probe:bearer` |
| PUT | `x-oidc-probe:bearer` | `x-oidc-probe:bearer` |
| PUT after custom string | omitted | `authorization:bearer` |
| PUT | null | `authorization:bearer` |

Each successful write was followed by a direct GET with the same header
result. The PUT sequence was repeated for each of the three create cases.
The server continued to return `hide_credentials: true` and `cache_ttl: 120`.
An empty-string PUT returned HTTP 400; it is not an established workaround.

These observations establish response materialization, not whether the field
is stored explicitly, supplied on reads, or passed to the converter. They do
not establish actual access-token forwarding. Verification for this work is
limited to control-plane config, as requested by the maintainer.

The original scenario reproduced the field-presence assertion failure at:

```text
/home/rspurgeon/go/e2e-artifacts/20261130-233816/
```

Local sanitized probe results are retained at:

```text
/home/rspurgeon/go/tmp/oidc-wire-results.json
```

The earlier controlled old/current binary comparison is recorded in #2893.
Both binaries now fail the same assertion; the SDK upgrade is not required
to reproduce it. The responsible server deployment remains unidentified.

## Planning and execution implications

- Preserve omission, explicit null, and strings in request serialization.
  Keep the targeted SDK patch; do not restore its serializer default.
- Omitted config keys are unmanaged during comparison, including recursively
  omitted keys in nested objects. A returned header alone causes no drift.
- Updates merge the observed config with declared fields before PUT. This
  preserves an omitted header and unrelated OIDC settings. A default returned
  after a raw omitted PUT does not establish preservation of a custom string;
  retain kongctl's merge behavior.
- Explicit null remains an instruction to clear. Do not equate it with
  `authorization:bearer`, reject it unconditionally, or derive a replacement
  from `hide_credentials`.
- Against the current response, a null manifest produces a config update on
  every plan. A baseline plan against the scenario's three existing
  strategies produced exactly one change: the null strategy's header from
  `authorization:bearer` to null. Preserve this visible mismatch rather than
  reporting convergence without evidence of clearing.
- Explicit strings remain managed: a differing string plans an update, and
  an equal observed string converges.
- `get` and `dump` retain observed fields. Their output is not evidence that
  omission and an explicit default have identical server semantics.

The regression tests cover response decoding, omitted request serialization,
config projection/merge, explicit null/string comparison, and preservation of
unrelated settings. The strict live scenario remains unchanged and failing
on the unresolved server contract. It is not replay-enabled, so no replay
membership or cassette change is needed.

## Pending upstream clarification

Confirm whether the server applies the default to stored configuration,
responses only, or converter input, and whether null still clears explicit
configuration. If the stored contract regressed, correct it upstream. If
responses alone materialize defaults, establish a reliable observation of
configured versus unconfigured state before changing planner comparison.

The responsible server-side change remains unconfirmed. Keep this preparation
incomplete until that contract is established; it does not resolve #2893 or
revalidate credential hiding.
