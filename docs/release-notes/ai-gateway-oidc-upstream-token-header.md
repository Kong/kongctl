# AI Gateway OIDC upstream token header migration

To clear a stored upstream token header, including a default set by an older
client, declare the following and apply once:

```yaml
config:
  upstream_access_token_header: null
```

Removing the field from the manifest preserves a null or string returned by
Konnect.
