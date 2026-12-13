# 06-ixp-bgp-peering

[![ci](https://github.com/Rodrick01/06-ixp-bgp-peering/actions/workflows/ci.yml/badge.svg)](https://github.com/Rodrick01/06-ixp-bgp-peering/actions/workflows/ci.yml)

An Internet Exchange Point lab for Containerlab. Two member ASes exchange routes through a
route server on a shared LAN. The topology and every router configuration are generated
from one model written in Go, and CI deploys the lab on every push and checks that it
works.

It started as a port of a public GoBGP tutorial, an IXP with a route server built on
Vagrant and VirtualBox, to containers. The Juniper routers of the tutorial are FRR
containers here, so the lab needs no licensed image.

## Topology

```mermaid
graph TD
    rs["rs<br/>GoBGP route server<br/>AS 65686"]
    ix(["ix-switch<br/>exchange LAN 10.173.176.0/24"])
    subgraph AS65001["AS 65001"]
        r1["r1<br/>FRR<br/>route reflector"]
        g2["g2<br/>GoBGP"]
        r4["r4<br/>FRR<br/>originates 10.1.4.0/24"]
    end
    subgraph AS65003["AS 65003"]
        r3["r3<br/>FRR<br/>originates 10.3.3.0/24"]
    end
    rs ---|.254| ix
    r1 ---|.1| ix
    g2 ---|.2| ix
    r3 ---|.3| ix
    r1 ---|10.1.14.0/24| r4
    r1 ---|10.1.12.0/24| g2
```

| Node | Software | AS | Router ID | Addresses | Role |
| --- | --- | --- | --- | --- | --- |
| `rs` | GoBGP 4.12.0 | 65686 | 10.173.176.254 | exchange 10.173.176.254 | Route server |
| `r1` | FRR 10.7.1 | 65001 | 10.1.0.1 | exchange 10.173.176.1, to r4 10.1.14.1, to g2 10.1.12.1 | Border router, route reflector of the AS |
| `g2` | GoBGP 4.12.0 | 65001 | 10.1.0.2 | exchange 10.173.176.2, to r1 10.1.12.2 | Second router of the AS on the exchange |
| `r4` | FRR 10.7.1 | 65001 | 10.1.0.4 | to r1 10.1.14.4, loopback 10.1.4.1 | Internal router, originates 10.1.4.0/24 |
| `r3` | FRR 10.7.1 | 65003 | 10.3.0.3 | exchange 10.173.176.3, loopback 10.3.3.1 | Originates 10.3.3.0/24 |
| `ix-switch` | Alpine 3.24.4 | | | | Linux bridge that joins the four exchange ports |
| `prometheus` | Prometheus 3.17.0 | | | host port 127.0.0.1:9090 | Scrapes the two GoBGP nodes |
| `grafana` | Grafana 13.3.3 | | | host port 127.0.0.1:3000 | Dashboard with two panels |

BGP sessions:

- `rs` with `r1`, `g2` and `r3` over the exchange LAN. The three are route-server clients:
  `rs` passes their routes on without adding AS 65686 to the path and without changing
  the next hop.
- `r1` with `r4` and with `g2` over their direct links, iBGP. `r1` reflects routes between
  the two.

What ends up in the tables:

- `r3` has 10.1.4.0/24 with AS path `65001` and next hop 10.173.176.1, which is `r1`.
  Both `r1` and `g2` announce that prefix to the route server. The route server compares
  router IDs to pick one, and `r1` has the lowest.
- `r1` and `g2` have 10.3.3.0/24 with AS path `65003` and next hop 10.173.176.3, which
  is `r3`. `r4` has it through `r1`.
- A ping between the loopbacks 10.1.4.1 and 10.3.3.1 goes `r4`, `r1`, `r3` and back
  the same way.

## What is in the repository

- `internal/lab/ixp.go`: the model, with the routers, AS numbers, addresses, sessions
  and image versions. Every generated file and every check takes them from here. Tests
  keep the GoBGP Dockerfile and the table above in step with it.
- `cmd/orchestrator`: renders the generated files from the model.
- Generated files, committed so that the lab can be read and deployed without running
  the generator. A test fails when one of them does not match the model.
  - `ixp-lab.clab.yml`: the Containerlab topology.
  - `configs/rs/gobgpd.toml`, `configs/g2/gobgpd.toml`: GoBGP configurations.
  - `configs/r1/frr.conf`, `configs/r3/frr.conf`, `configs/r4/frr.conf`: FRR
    configurations.
  - `configs/prometheus/prometheus.yml`: scrape targets.
  - `lab.mk`: image names for the Makefile.
- `images/gobgp`: Dockerfile that packages a GoBGP release, checked against its
  published SHA-256.
- `configs/frr/daemons`, `configs/frr/vtysh.conf`: shared by the three FRR nodes.
- `configs/grafana`: data source and dashboard.
- `cmd/verify`: checks a deployed lab against the model. CI runs it, and `make verify`
  runs it by hand.
- `internal/verify/testdata/lab`: what the checks got from the lab in one CI run, saved
  with `go run ./cmd/verify -record <directory>`. The unit tests replay it.

## Run

Needs a Linux host with Docker, Containerlab, Go and make. The image build needs
BuildKit, the default builder since Docker 23. The lab is tested in CI, on a GitHub
`ubuntu-latest` runner with Containerlab 0.83.0. It has not been run on any other host.

```bash
make deploy    # build the GoBGP image, then: sudo containerlab deploy --topo ixp-lab.clab.yml
make verify    # the checks that CI runs
make failover  # move the traffic of AS 65001 from r1 to g2 and back, then verify again
make state     # BGP tables, routing tables, traceroutes and logs
make destroy
```

Nothing has to be prepared on the host. The exchange LAN is a bridge inside the
`ix-switch` container, not on the host. `make verify`, `make failover` and `make state`
run `docker exec`, so they need the same access to Docker that `docker ps` needs.
`make deploy SUDO=` runs Containerlab without `sudo`.

To look around:

```bash
docker exec -it r3 vtysh -c 'show bgp ipv4 unicast'
docker exec -it rs gobgp neighbor
docker exec -it rs gobgp neighbor 10.173.176.3 local
```

Prometheus is at http://127.0.0.1:9090 and Grafana at http://127.0.0.1:3000. Grafana
shows the dashboard "IXP lab" without a login.

To change the lab, edit `internal/lab/ixp.go` and run `make generate` and `make test`.

## What CI checks on every push

The first job runs `gofmt`, `go vet`, `go build` and `go test`. The tests cover the
model, check that the committed generated files are what the generator renders, and run
the checks of `cmd/verify` against answers recorded from a real deploy.

The second job installs Containerlab on an `ubuntu-latest` runner, builds the GoBGP
image and then:

1. Lets each daemon parse its configuration without starting: `gobgpd --dry-run` for the
   two GoBGP files and `vtysh --dryrun` for the three FRR files.
2. Deploys the lab with `containerlab deploy`.
3. Runs `cmd/verify`, which repeats its checks until all pass and fails the job if they
   do not within three minutes:
   - Each of the five BGP sessions is established, seen from both ends.
   - The route server has received from each client the prefix of the client's AS and
     nothing else.
   - `r1`, `g2` and `r4` have 10.3.3.0/24 with AS path `65003`, and `r3` has 10.1.4.0/24
     with AS path `65001`. The route server AS 65686 is in none of them.
   - On the exchange LAN the next hop is the address of the member router, not of the
     route server: 10.173.176.3 at `r1` and `g2`, 10.173.176.1 at `r3`.
   - On the FRR routers those routes are installed in the kernel as BGP routes.
   - The kernel of `g2` would forward a packet that arrives from the exchange for
     10.1.4.0/24 to `r1`. This is asked with `ip route get`.
   - Three pings from 10.1.4.1 to 10.3.3.1 and three the other way are all answered.
   - Prometheus has `bgp_peer_session_state` with value 6, established, for every
     neighbor of `rs` and of `g2`.
   - Every panel query of the Grafana dashboard returns data when it is run through
     Grafana and its data source.
4. Runs the failover test, `cmd/verify -failover`. It shuts down the session between
   `r1` and the route server and waits until the route server has lost it, `r3` has
   10.1.4.0/24 with next hop 10.173.176.2, which is `g2`, installed in its kernel, and
   the pings in both directions are answered. The packets of `r3` now cross `g2` and its
   static route. Then it brings the session back and repeats all the checks of step 3,
   so the next hop at `r3` has to return to `r1`.
5. Prints the BGP tables, the routing tables, traceroutes between the loopbacks and the
   container logs, whether the checks passed or not.

## Notes on the tools

Things that had to be checked against the pinned versions to make the lab run. Each one
was seen in a CI run of this repository, several of them by breaking the lab on purpose
in a temporary step:

- `gobgpd -d` is `--dry-run`: it reads the configuration and exits. `-p` is
  `--log-plain`, not a port. The metrics are served on the address given with
  `--pprof-host`, under `--metrics-path`.
- `gobgpd` rejects a configuration with a key it does not know. A `[global.timers.config]`
  table stops it with `'global' has invalid keys: timers`. Timers are set per neighbor.
- The GoBGP metrics are named `bgp_peer_session_state`, `bgp_routes_received`,
  `bgp_routes_accepted` and `bgp_routes_advertised`, with the labels `peer` and
  `description`. A session state of 6 is established.
- GoBGP leaves the kernel routing table alone: the only route to another router in the
  kernel of `g2` is the static one. See the limits.
- FRR 10.7.1 drops the routes of a route server when `enforce-first-as` is on for that
  neighbor, which is the default, because the first AS in the path is not the AS of the
  route server. The session stays established with zero prefixes. The clients have
  `no neighbor <route server> enforce-first-as`.
- With its default profile FRR accepts and announces nothing on an eBGP session that has
  no policy, and shows `(Policy)` in the summary. Each eBGP neighbor has an inbound and
  an outbound route-map, and the outbound one lets only the prefix of the AS out.
- Between two eBGP paths that are otherwise equal GoBGP prefers the older one. Without
  `external-compare-router-id` on the route server, `r3` kept `g2` as next hop after the
  failover test had brought the session of `r1` back.
- Without the static route the kernel of `g2` sends packets for 10.1.4.0/24 to the
  default route of the management network.

## Limits

- IPv4 only.
- `g2` forwards with a static route, not with what it learns from BGP. GoBGP keeps its
  routes in its own RIB. It can hand them to FRR's zebra, but its zebra client supports
  FRR up to 8.2 and the lab runs 10.7.1. The generator gives `g2` a static route to
  10.1.4.0/24 through `r1`, so that it does not drop traffic for the prefix it
  announces. Its kernel has no route to the prefixes of the other members: it forwards
  packets for them only in one direction and does not answer them. A traceroute from
  `r3` through `g2` shows no reply at that hop.
- `g2` reaches the rest of AS 65001 only through `r1`. It takes over when `r1` loses its
  session with the route server, not when `r1` goes down.
- AS 65001 has no IGP. `r1` sets itself as next hop on every route it sends to `r4` and
  `g2`.
- The route server accepts whatever its clients announce. There are no IRR or RPKI
  filters and no prefix limits. The only filter is the export policy of each member.
- Sessions have no authentication. Grafana gives read access without a login. Prometheus
  and Grafana are published on 127.0.0.1 only.
- The timers are short, 3 seconds keepalive and 9 seconds hold, to see failures fast.
- The failover test covers one case, a session shut down by its own router. Nothing
  tests a router or a link going down.
- CI runs on x86-64 with the versions in the table, and that is the only place the lab
  has run. `images/gobgp` also has the checksum of the arm64 release, but that build has
  never been run.
- The containers are named after the nodes, `r1`, `rs` and so on, which can clash with
  other containers on the same host.

## License

MIT. See [LICENSE](LICENSE).
