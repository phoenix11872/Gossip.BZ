# Production Incident Response Runbook

This runbook defines severity levels, on-call escalation timelines, mitigation procedures for Redis and PostgreSQL outages, and postmortem requirements for platform engineering.

## Severity Levels and SLAs

| Severity | Definition | Initial Response | Status Page Update Cadence |
| --- | --- | --- | --- |
| SEV-1 | Complete outage or payment processing failure affecting >10% of traffic | Within 5 minutes | Every 15 minutes |
| SEV-2 | Major feature degradation, elevated 5xx rate (>2%), or p99 latency >3s | Within 15 minutes | Every 30 minutes |
| SEV-3 | Minor bug or single non-critical subsystem degraded with workaround | Within 2 hours | Every 2 hours |
| SEV-4 | Cosmetic issue or internal tooling warning with no customer impact | Next business day | Not required |

### Escalation Matrix

1. **Primary On-Call Engineer:** Acknowledges PagerDuty alert and assumes Incident Commander (IC) role until handed off.
2. **Secondary On-Call Engineer:** Auto-paged if primary does not acknowledge within **5 minutes** for SEV-1 or **15 minutes** for SEV-2.
3. **Engineering Manager & VP of Infrastructure:** Notified immediately on any SEV-1 lasting longer than **20 minutes** or any suspected security breach.

## Redis Cluster Outage Playbook

### Symptoms

- Spike in `READONLY` or `connection refused` errors on port `6379`.
- Semantic cache and session store circuit breakers transition to `open`, causing requests to fall back to direct database/origin paths.
- p99 API latency rises above 1.5 seconds due to cache bypass.

### Mitigation Steps

1. Verify Redis container/node health and memory saturation (`INFO memory` and `evicted_keys`).
2. Confirm circuit breakers are protecting downstream services; do **not** disable circuit breakers during an outage.
3. If memory utilization exceeds **90%**, temporarily lower non-essential cache TTLs from `24h` to `2h` and verify `maxmemory-policy` is set to `allkeys-lru`.
4. If the primary shard is unresponsive for more than **60 seconds**, trigger Redis Sentinel / cluster failover to promote the healthiest replica.
5. Monitor cache warm-up after recovery to guard against cache stampedes (ensure singleflight coalescing is active).

## PostgreSQL Primary Failover Procedure

1. Confirm primary unavailability from at least two availability zones before initiating failover to avoid split-brain writes.
2. Put write-heavy background workers into pause mode via the feature flag `workers.writes_paused=true`.
3. Promote the replica with the lowest replication lag (`pg_last_wal_replay_lsn()`), verifying lag is under **5 seconds** to minimize RPO loss.
4. Update the PgBouncer connection pooler upstream endpoint and reload configuration (`RELOAD;`) without dropping healthy idle pools.
5. Run the smoke-test transaction suite and verify error rates drop below **0.1%** for 10 consecutive minutes before resolving the incident.

## Postmortem Requirements

- A blameless postmortem is mandatory for every **SEV-1** and **SEV-2** incident.
- The draft must be published within **48 hours** of incident resolution and reviewed in the weekly Thursday reliability review.
- Every postmortem must include: an exact UTC timeline, root cause analysis (5 Whys), customer impact quantification, what worked well, and concrete remediation action items with owners and due dates.
- Action items tagged `P0-reliability` must be scheduled into the immediately following sprint.
