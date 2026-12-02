# Distributed Cache Architecture Notes

This document contains sample technical notes for testing markdown ingestion, chunking, embedding generation, and vector storage in Gossipz.BZ.

## Overview

Modern distributed systems rely heavily on low-latency caching layers to reduce database read pressure and improve tail latencies across microservices. When designing a cache topology, engineers must balance consistency guarantees, memory utilization, eviction policies, and network round-trip overhead.

In a typical read-through architecture, the application queries the cache before falling back to persistent storage. On a cache miss, the service fetches the record from the primary database, populates the cache with a bounded Time-To-Live (TTL), and returns the payload to the caller.

## Eviction and Memory Management

When cache capacity reaches its configured upper bound, an eviction strategy determines which keys are removed to make room for incoming writes:

- **LRU (Least Recently Used):** Evicts items that have not been accessed for the longest duration. Works well for workloads with strong temporal locality.
- **LFU (Least Frequently Used):** Tracks access frequency and removes keys with the lowest hit counts, protecting hot items against transient scan workloads.
- **Random / TTL-based:** Simple and low-overhead when keys naturally expire within predictable windows.

### Handling Cache Stampedes

A cache stampede (also called the thundering herd problem) happens when a popular key expires and dozens of concurrent requests simultaneously miss the cache and query the origin database. Common mitigations include:

1. **Request coalescing (singleflight):** Only one in-flight request computes or fetches the missing value while other callers wait for the shared result.
2. **Probabilistic early expiration:** Refreshing keys slightly before their actual TTL elapses based on remaining lifetime and recomputation cost.
3. **Stale-while-revalidate:** Serving slightly outdated cached entries immediately while asynchronously refreshing them in the background.

## Vector Indexing and Hybrid Search

Beyond key-value lookups, in-memory stores like Redis can maintain dense vector indexes alongside scalar metadata fields. During document ingestion, text is split into overlapping markdown-aware chunks, converted into fixed-dimension embedding vectors, and stored as hash or JSON documents.

At query time, an approximate nearest neighbor (ANN) algorithm such as HNSW locates the top-k semantically closest chunks, which can then be combined with keyword filters or re-ranked before passing context to downstream consumers.

## Operational Checklist

- Monitor hit ratio, eviction rate, and p99 command latency continuously.
- Configure explicit timeouts and circuit breakers so cache unavailability degrades gracefully rather than cascading into service outages.
- Version cache key prefixes whenever serialized payload schemas change incompatibly.
