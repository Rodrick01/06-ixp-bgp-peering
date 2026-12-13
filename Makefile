# Entry points of the lab. CI runs these same targets.

# lab.mk is generated from the model. It sets TOPOLOGY, FRR_IMAGE, GOBGP_IMAGE
# and GOBGP_VERSION.
include lab.mk

SUDO ?= sudo

.PHONY: generate test image check-configs deploy verify failover state destroy

# Render the topology and the node configurations from internal/lab.
generate:
	go run ./cmd/orchestrator

test:
	go test ./...

# Build the GoBGP image from the upstream release.
image:
	docker build --build-arg GOBGP_VERSION=$(GOBGP_VERSION) --tag $(GOBGP_IMAGE) images/gobgp

# Let each daemon parse its generated configuration without starting it.
check-configs: image
	@set -e; for f in configs/*/gobgpd.toml; do \
		echo "gobgpd --dry-run: $$f"; \
		docker run --rm --volume "$(CURDIR)/$$f:/etc/gobgp/gobgpd.toml:ro" $(GOBGP_IMAGE) \
			gobgpd --dry-run --log-plain --config-file=/etc/gobgp/gobgpd.toml; \
	done
	@set -e; for f in configs/*/frr.conf; do \
		echo "vtysh --dryrun: $$f"; \
		docker run --rm \
			--volume "$(CURDIR)/configs/frr/vtysh.conf:/etc/frr/vtysh.conf:ro" \
			--volume "$(CURDIR)/$$f:/etc/frr/frr.conf:ro" $(FRR_IMAGE) \
			vtysh --dryrun --inputfile /etc/frr/frr.conf; \
	done

deploy: image
	$(SUDO) containerlab deploy --topo $(TOPOLOGY)

# Check sessions, routes, forwarding and metrics of the deployed lab.
verify:
	go run ./cmd/verify

# Shut down the route server session of the router the exchange prefers for an
# AS, check that the second router of the AS takes over, bring the session
# back and verify again.
failover:
	go run ./cmd/verify -failover

# Print the BGP tables, the routing tables and the logs of the deployed lab.
state:
	go run ./cmd/verify -state

destroy:
	$(SUDO) containerlab destroy --topo $(TOPOLOGY) --cleanup
