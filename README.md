# 06-ixp-bgp-peering

[![ci](https://github.com/Rodrick01/06-ixp-bgp-peering/actions/workflows/ci.yml/badge.svg)](https://github.com/Rodrick01/06-ixp-bgp-peering/actions/workflows/ci.yml)

An Internet Exchange Point topology for Containerlab, generated from Go.

**Work in progress.** The topology renders, but it does not come up as a working IXP yet.
The gaps are listed below.

![IXP topology](ixp_containerlab_topology.png)

It started as a port of a public GoBGP tutorial, an IXP with a route server built on
Vagrant and VirtualBox, to containers.

## What is here

- `cmd/orchestrator`: a small Go program. The topology is declared as Go structs and
  rendered through `topology.tmpl` into `ixp-lab.clab.yml`.
- `configs/rs_gobgpd.toml`: a GoBGP route server (AS 65686) with three clients.
- `configs/g2_gobgpd.toml`: a GoBGP router (AS 65001) that peers with the route server and
  with `r1`.
- `configs/prometheus.yml` and `configs/grafana/`: Prometheus and a Grafana dashboard with
  two panels, sessions up and accepted routes.

The topology has three Juniper vMX routers (`r1`, `r3`, `r4`), two GoBGP nodes (`g2`,
`rs`), a Linux bridge as the exchange LAN (`ix-switch`), a utility container, Prometheus
and Grafana.

## Status

What works:

- CI runs `gofmt`, `go vet` and `go build` on every push.
- CI also renders the topology and checks that it has 9 nodes and 6 links.

Known gaps:

- The GoBGP daemons are started with a dry-run flag, so they check their configuration and
  exit. No BGP session comes up.
- The three vMX routers have no configuration in this repo. Their image
  (`vrnetlab/vr-vmx`) has to be built locally from a Juniper image you are licensed to use.
- Addresses live in two places: the Go code and the TOML files.
- There are no tests, and CI does not deploy the lab. It has not been deployed end to end
  from this repo.

## Run

Needs Linux, Docker, Containerlab and Go.

```bash
go run ./cmd/orchestrator
sudo clab deploy -t ixp-lab.clab.yml
```

Containerlab expects the `ix-switch` bridge to exist on the host before the deploy.

## Next

- Replace the vMX routers with nodes that carry their own configuration.
- Start the BGP daemons for real and check sessions and routes.
- Keep addresses in a single source.
- Make CI deploy the lab and fail when a session does not establish.

## License

MIT. See [LICENSE](LICENSE).
