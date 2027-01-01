<div align="center">

<img src="https://github.com/CoreLightMc.png?size=256" width="140" alt="CoreLight" />

# CoreLight

**Fast, lightweight, multi-threaded server software for Minecraft: Bedrock Edition, written in Go.**

![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![Bedrock](https://img.shields.io/badge/Bedrock-1.20.0--26.70-7C3AED?style=for-the-badge)
![Architecture](https://img.shields.io/badge/Architecture-Multi--Threaded-8B5CF6?style=for-the-badge)
![License](https://img.shields.io/badge/License-LGPL--3.0-A78BFA?style=for-the-badge)

[**Actions**](https://github.com/CoreLightMc/CoreLight/actions) · [**Documentation**](docs/GUIDE.md) · [**Roadmap**](docs/ROADMAP.md) · [**Changelog**](changelog)

</div>

---

CoreLight is a Minecraft: Bedrock Edition server engine built for performance, flexibility and scalability. Independent world loops make use of multiple CPU cores, while native protocol support allows players on different Bedrock versions to join the same server.

## Features

- **Multi-threaded architecture** — concurrent world simulation and asynchronous tasks.
- **Multi-version support** — native support for multiple Bedrock protocol revisions without a separate translator.
- **Plugins in Go and Rust** — a stable, versioned [plugin API](docs/api/guide.md) with official SDKs. Plugins run isolated as WebAssembly, one file for every system.
- **Native Go plugins** — compiled into the server, with access to everything.
- **World management** — LevelDB, multiple worlds and read-only maps.
- **Clear about problems** — when something breaks, the log says what it was, which plugin caused it and what to do.
- **Modern networking** — RakNet, experimental NetherNet and WaterdogPE support.
- **Extensible by design** — custom blocks, items, resource packs, MySQL and Redis.

## Getting Started

CoreLight is in development. When authorized, run the manual Build workflow in [Actions](https://github.com/CoreLightMc/CoreLight/actions) and download its Windows or Linux artifact within one day. No new releases are published until the project is ready. To write plugins, start with the [plugin API guide](docs/api/guide.md); its pages for [Go](docs/api/go.md) and [Rust](docs/api/rust.md), the [reference](docs/api/reference.md) and the [events](docs/api/events.md) have the details. To modify the engine, see the [developer guide](docs/GUIDE.md), [examples](examples) and [AI reference](AI.md).

> **Development status:** CoreLight is currently in pre-release development. See the [roadmap](docs/ROADMAP.md) for feature coverage and known limitations.

## License

Licensed under [LGPL-3.0](LICENSE). See [NOTICE.md](NOTICE.md) for acknowledgements.

<div align="center">

**Lightweight by design. Built to scale.**

</div>
