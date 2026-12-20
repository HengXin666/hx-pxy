# Agent Note: Mihomo owns an explicitly enabled TUN

Status: implemented

Decision-ID: managed-tun

## Code

- `internal/dataplane/mihomo/compiler_tun.go`
- `internal/systemsettings/tun.go`

## Problem

Operators need host-wide proxy routing without manually maintaining a second proxy client, but enabling it changes host routing and requires privileges.

## Decision

Settings carry an opt-in tun object; omitted updates preserve it. The compiler validates the chosen enabled group, requires DNS, generates hx-pxy-tun and an IN-TYPE,TUN default rule before MATCH. Private destinations are excluded; auto-redirect stays off. Apply readiness checks the actual interface and rolls back on failure. Only the optional data-plane systemd drop-in grants network capabilities; the installer does not activate it.

The TUN block sets its own policy routing: `iproute2-table-index: 2468` and `iproute2-rule-index: 9100` (rules 9100-9110), not Mihomo's defaults 2022 / 9000-9010, which every Mihomo based client (Clash Verge's core) also uses. On 2026-12-20 both TUNs shared table 2022, and stopping hx-pxy's daemon made our Mihomo delete rules 9000-9010, Clash Verge's included, which cut the host off the network until Clash's TUN was toggled. The TUN bypass rules at 8990 stay ahead of the new range. The client document also leaves the TUN off while a foreign TUN device is up (compiler_client.go loadClientDocument): the stored switch was only checked when it was turned on, so a daemon restart next to Clash Verge used to bring up a second TUN; the status keeps reporting foreign_tun. The compile marks that document `TUNWithheld`, and once the foreign TUN is gone the supervisor applies again so the TUN comes back on its own (supervisor.go reconcileWithheldTUNLocked, retries bounded to 5 per 10 minutes). The same helper covers the opposite order (#51 R4): a foreign TUN that comes up after ours makes the supervisor apply again, which withholds our TUN with foreign_tun, on the same retry window.

## Alternatives considered

- **Do nothing / reuse existing:** Keeping explicit listeners only has no host route risk, but cannot serve programs that ignore proxy environment variables.
- **Keep Mihomo's default table and rule index:** nothing to configure, but two Mihomo cores on one host then share table 2022 and delete each other's rules; rejected after the 2026-12-20 outage.
- **Alternative:** Automatically granting capabilities and rewriting firewall rules would be turnkey, but silently enlarges privileges and can interrupt Docker and remote administration.

## Consequences

Host permissions remain an operator step. Site rules retain precedence. A second TUN is refused while another is up; if both still end up running, their rules no longer delete each other, though the lower rule range (the other client's 9000) wins; no privileged host mutation is part of tests. Parser and default/invalid-group tests are not proof of real host TUN connectivity.

## Testing

internal/systemsettings/tun_test.go; internal/dataplane/mihomo/compiler_tun_test.go; docs/NETWORK_OPERATIONS.md
