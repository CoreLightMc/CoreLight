# Notice

CoreLight is licensed under the GNU Lesser General Public License, version 3 (see [LICENSE](LICENSE)).

Parts of it are derived from other projects:

- Game behaviour is based on PocketMine-MP by the PocketMine Team, in the version maintained by NetherGames (LGPL-3.0). It has been
  rewritten in Go and changed.
- The packets are in the module [BedrockProtocol](https://github.com/CoreLightMc/BedrockProtocol) (LGPL-3.0), which is translated from the
  project of the same name by the same teams. `protocol/protocol.go` and `nbt/nbt.go` only refer to it.
- The game data is in the module [BedrockData](https://github.com/CoreLightMc/BedrockData), whose sources are under CC0-1.0. Both modules
  have a NOTICE of their own with the exact sources.
- Some ideas, such as a loop for every world, come from Dragonfly (MIT). None of its code is included.

The connection itself uses ready-made libraries: go-raknet for RakNet, and go-nethernet with Pion for NetherNet.
WebAssembly plugins are run by wazero (Apache-2.0), which is used unchanged.
Plugins reach MySQL with go-sql-driver/mysql (MPL-2.0), which is used unchanged.
Libraries are listed in `go.mod` and keep their own licences.
