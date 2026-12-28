# Notice

CoreLight is licensed under the GNU Lesser General Public License, version 3 (see [LICENSE](LICENSE)).

Parts of it are derived from other projects:

- Game behaviour, and the code in `protocol/*_gen.go` (translated by `tools/protogen`), are based on PocketMine-MP and BedrockProtocol
  by the PocketMine Team, in the versions maintained by NetherGames. Both are LGPL-3.0. They have been rewritten in Go and changed.
- `gamedata/gamedata.zip` is collected by `tools/gamedata` from the data packages of the same projects.
- Some ideas, such as a loop for every world, come from Dragonfly (MIT). None of its code is included.

The connection itself uses ready-made libraries: go-raknet for RakNet, and go-nethernet with Pion for NetherNet.
Plugins reach MySQL with go-sql-driver/mysql (MPL-2.0), which is used unchanged.
Libraries are listed in `go.mod` and keep their own licences.
