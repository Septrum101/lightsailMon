# Lightsail Monitor
An AWS Lightsail monitor service that can auto change blocked IP.
## Feature
- Support message push when IP is changed via `PushPlus` or `Telegram Bot`.
- Support auto sync IP with `Cloudflare` and `Google Domain`
- Support IPv4-only, dual-stack and IPv6-only instances, with the IPv4 and the IPv6 address under the same or different domains

## Project layout
```
cmd/lightsailmon/   # entry point (flags, config load, signals)
internal/
  config/           # config file: schema, loading, validation, version
  monitor/          # the checks: schedule, worker pool, rotations, hot reload
    service.go      # Service, its lifecycle, the schedule, the worker pool
    connectivity.go # whether this host can reach the internet over IPv4 / IPv6
    cycle.go        # probe every node, collect the blocked ones
    renew.go        # managed static IP lifecycle, rotations per instance
    nodes.go        # build the nodes, wire the DDNS provider and the notifier
    reload.go       # run until a signal, reload on config change
  node/             # one monitored address: probe, rotate, DNS sync, notify
  lightsail/        # every Lightsail call: client, instance addresses and types, static IP
  ipfamily/         # address family (tcp4 / tcp6) and its DNS record type
  ddns/             # Cloudflare / Google DynDNS clients
  notify/           # Telegram / PushPlus senders
  httpclient/       # retrying HTTP client shared by the gate and the senders
  backoff/          # cancellable exponential backoff
release/            # config templates (real config stays local, git-ignored)
```
## How to use
refer:  [config.example.yml](release/config.example.yml)
```yml
LogLevel: warn # Log level: debug, info, warn, error
Internal: 300 # Time to check the node connection (unit: second)
Timeout: 15 # Timeout for the tcp request (unit: second)
Concurrent: 20 # Max concurrent on nodes check
Ipv6: false # Check over tcp6 too; this host then needs IPv6 connectivity

DDNS:
  Enable: true
  Provider: cloudflare
  Config:
    CLOUDFLARE_EMAIL: test@test.com
    CLOUDFLARE_API_KEY: YOUR_TOKEN
#  Provider: google
#  Config:
#    GOOGLEDOMAIN_USERNAME: username
#    GOOGLEDOMAIN_PASSWORD: password

Notify:
  Enable: false
  Provider: pushplus
  Config:
    PUSHPLUS_TOKEN: YOUR_TOKEN
#  Provider: telegram
#  Config:
#    TELEGRAM_APIHOST: PROXY.YOUR_DOMIAN.COM
#    TELEGRAM_CHATID: 123
#    TELEGRAM_TOKEN: YOUR_TOKEN

# One entry per instance. Network lists the address families to check,
# tcp4 and/or tcp6, and defaults to [tcp4]. Domain names the A record of
# the IPv4 address; Ipv6Domain names the AAAA record of the IPv6 address,
# defaults to Domain, and turns the tcp6 check on when set.
Nodes:
  # A dual-stack instance with a name for each address
  - AccessKeyID: YOUR_AWS_AccessKeyID
    SecretAccessKey: YOUR_AWS_SecretAccessKey
    Region: ap-northeast-1 # AWS service endpoints, check https://docs.aws.amazon.com/general/latest/gr/rande.html for help
    InstanceName: Debian-1
    Domain: node1.test.com # The A record
    Ipv6Domain: node1-v6.test.com # The AAAA record
    Port: 8080 # The node port

  # A dual-stack instance with one name, holding an A and an AAAA record
  - AccessKeyID: YOUR_AWS_AccessKeyID
    SecretAccessKey: YOUR_AWS_SecretAccessKey
    Region: ap-northeast-1
    InstanceName: Debian-2
    Network: [tcp4, tcp6]
    Domain: node2.test.com
    Port: 8080

  # An IPv6-only instance: watched and kept in DNS, but its IPv6 address is
  # never rotated
  - AccessKeyID: YOUR_AWS_AccessKeyID
    SecretAccessKey: YOUR_AWS_SecretAccessKey
    Region: ap-northeast-1
    InstanceName: Debian-3
    Network: [tcp6]
    Domain: node3.test.com
    Port: 8080

  # An IPv4-only instance: Network can be left out
  - AccessKeyID: YOUR_AWS_AccessKeyID
    SecretAccessKey: YOUR_AWS_SecretAccessKey
    Region: ap-northeast-1
    InstanceName: Debian-4
    Domain: node4.test.com
    Port: 8080
```
### Nodes
One `Nodes` entry is one instance. What is watched, and what happens when it is blocked:

| Instance | `tcp4` is watched | `tcp6` is watched |
|---|---|---|
| IPv4-only | the IPv4 is rotated | switched to dual-stack first, then the IPv6 is rotated |
| dual-stack | the IPv4 is rotated | the IPv6 is rotated |
| IPv6-only | a warning is logged every cycle, nothing is changed | watched and kept in DNS, the IPv6 is **not** rotated |

- `Network` lists the families to watch and defaults to `[tcp4]`.
- `Domain` names the A record of the IPv4 address. `Ipv6Domain` names the AAAA record of the IPv6 address, defaults to `Domain`, and turns the `tcp6` watch on when set.
- Watching `tcp6` needs `Ipv6: true` and IPv6 connectivity on the host running this tool.
- An IPv6 address is rotated by switching dual-stack off and on, which does not change the instance bundle. That is why an IPv6-only instance is left alone.
### Installation
#### Docker (recommend)
Rename `config.example.yml` to `config.yml` and fill with right params, and then run those command:
```shell
docker run -d -v .:/etc/LightsailMon
```
#### Changing the config
The config file is reloaded when it changes, without a restart. How it is mounted decides what counts as a change:
- Mounted as a directory, as above: every edit, by hand or by any editor.
- Mounted as a single file (`-v ./config.yml:/app/config.yml`): edit the file in place (`cat > config.yml`, `nano`). An editor that saves by replacing the file (`vim`, `sed -i`) leaves the container on the old file until the container is restarted.

A file that cannot be read, or that does not validate, is not applied: the error is logged and the previous config stays in effect.
#### Others
Currently not supported
## Sponsors
Thanks to the open source project license provided by [Jetbrains](https://www.jetbrains.com/)
