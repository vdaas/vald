# Rust QBG agent (draft)

This is an opt-in agent using the existing tonic services and the QBG binding
over NGT. No Go agent, protobuf definition, or default deployment is replaced.

- Mutations are queued in memory. GetObject and Exists see that queue; Search
  uses the generation built by CreateIndex. Older timestamps cannot overwrite
  a newer visible object.
- CreateIndex builds a private generation, then makes it visible to Search.
  Fewer than 100 vectors default to exact L2 search; QBG trains when the
  collection reaches the configured threshold. A trained generation is
  updated using native QBG inserts and removes on a private copy.
- SaveIndex publishes the native files and UUID/timestamp manifest together.
  Flush performs both operations. On restart the agent loads the last
  published manifest, not an unfinished candidate. Use a dedicated, local
  filesystem path and one writer per index. Existing indexes without this
  manifest are not imported.
- This draft supports L2. Optional query filters, other query modes, and
  Kubernetes rollout/configuration are not part of this change. Index
  mutations copy the trained native index, so disk/latency costs need
  measurement before a production rollout.

The binary reads the normal server configuration from
`/etc/server/config.yaml`. Set `qbg.dimension` and `qbg.index_path`.
`qbg.min_training_vectors` can raise the default threshold of 100.

## Why CXX

The existing Cargo shim already calls a C ABI. [Crubit] can generate Rust
bindings for C++, but that would bring an additional C++ build and toolchain
integration for a small interface. The shim instead makes the borrowed input
and owned result explicit and translates C++ exceptions on the Rust boundary.

```sh
make test/rust/qbg
make test/rust/agent
```

The agent tests use real NGT/QBG and a loopback tonic client to check warmup
search, mutation, flush, and restart. They do not stand in for Gateway or
Kubernetes end-to-end coverage.

[Crubit]: https://crubit.rs/overview/cmake#rust-bindings-for-a-c-library
