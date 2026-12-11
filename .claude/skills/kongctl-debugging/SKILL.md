---
name: kongctl-debugging
description: >
  Debug kongctl HTTP requests and Konnect API communication. Use when
  inspecting requests, responses, or trace logging.
---

# HTTP Request Debugging

Enable trace logging to see HTTP requests/responses:

```sh
# Via flag
kongctl apply --plan plan.json --log-level trace

# Via config file (in $XDG_CONFIG_HOME/kongctl/config.yaml or $HOME/.config/kongctl/config.yaml)
log_level: trace

# Via environment variable
KONGCTL_LOG_LEVEL=trace kongctl apply --plan plan.json
```
