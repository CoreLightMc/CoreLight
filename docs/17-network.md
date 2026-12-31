# 17. Networking, Proxies, and Resource Packs

[Guide Contents](GUIDE.md)

## Behind a Proxy

Set `xbox-auth=off` in `server.properties` and specify the proxy address in `corelight.yml`:

```yaml
proxies: [127.0.0.1]
```

The backend port **must not be publicly accessible**; otherwise anyone can join using any name. Addresses in this list are trusted to report the player's IP and Xbox identity, so do not add unrelated addresses.

## Without internet

The server starts and runs without any connection to the internet, for example in a network that is cut off from the rest of the world. Nothing is downloaded at the start; [what plugins need](api/building.md#servers-without-internet) can be prepared.

With `xbox-auth=on`, each login is signed by Mojang's service, and the server checks it with the service's public keys. It fetches them when the first player joins and keeps them in `cache/xbox-keys.json` for up to 30 days. So after a restart without internet, players whose game still has a valid login get in. The keys are renewed in the background as soon as the service can be reached.

If there are no keys, or the login isn't valid, the player is refused. A missing connection never lets anyone in without a check. The game itself also needs the internet from time to time to get a new login; the server can't change that. For players in a closed network, a trusted proxy with its own check of players is the safe way. Turn `xbox-auth` off only there or for tests: without it anyone can join with any name.

## NetherNet: The New Connection Transport

Newer game clients try this transport first and fall back to the previous transport (RakNet) if it does not respond. It is disabled by default.

```yaml
transports: [raknet, nethernet]
```

- Two ports are required: **TCP** on the configured `server-port`, and **UDP**, which defaults to the next port if not specified. Open both on the host.
- The server key is generated in `nethernet.key`. Do not delete or share it.
- Without an HTTPS certificate, the game may ask on the first connection whether the server is trusted. Configure the certificate and key under `nethernet`, in the `certificate` and `key` fields.
- Behind a router, specify the public IP in `addresses`.

## Resource Packs

Place packs in `run/resource_packs` and list their names in `run/resource_packs/resource_packs.yml`; higher entries take precedence:

```yaml
force_resources: true
resource_stack:
  - Textures.zip
```

An encrypted pack `Pack.zip` needs its companion key file `Pack.zip.key`. Increment `version` in `manifest.json` whenever a pack changes; otherwise the client may display an older version.

The server generates the custom item and block pack automatically. It need not be included in this list; see [custom items](15-custom-items.md).

## Packets (Advanced)

`server.PacketReceiveEvent` and `server.PacketSendEvent` expose network packets; `p.Send(…)` sends packets. Packet types are in `corelight/protocol`. Use these only when a simpler API is unavailable: these events fire frequently, and packets differ between game versions. While a plugin handles `PacketSendEvent`, movements can't be sent for many players together, which costs a lot of CPU time in a world with hundreds of players. `p.Protocol()` returns the player's protocol version (766 corresponds to 1.21.50).

## Simulated Players

`s.Simulate(client)` lets a plugin play a client, for tests with many players. Nobody can use it from outside, and `xbox-auth` can stay on: nothing goes over the network. The server still does all the work of a real player, such as encoding, compressing and encrypting chunks, so measurements stay honest. Only the network itself is missing.

```go
func connect(s *server.Server, skin *server.Skin) (*server.SimulatedClient, error) {
	c := &server.SimulatedClient{Name: "Tester", Skin: skin, Ping: 50 * time.Millisecond}
	c.Receive = func(pk protocol.Packet) {
		// Answer like the game does, with c.Send(…).
	}
	return c, s.Simulate(c)
}
```

- `Receive` must answer or the player doesn't get into a world: `ResourcePacksInfoPacket` and `ResourcePackStackPacket` with a `ResourcePackClientResponsePacket`, `StartGamePacket` with a `RequestChunkRadiusPacket`, and the first `PlayStatusPacket` with `PLAYER_SPAWN` with a `SetLocalPlayerAsInitializedPacket`. On the way into another world, the server's `PlayerActionPacket` with `DIMENSION_CHANGE_ACK` must be sent back.
- `Receive` runs in several goroutines, must be quick and must not change packets. It doesn't get the movements of other players.
- `c.Leave()` ends the connection, `c.Done()` is closed when it has ended, and `c.Traffic()` counts the bytes.
- `p.Simulated()` tells such a player from a real one. Nothing about them is saved, and they can't use the name of an operator.

The plugin in `tools/fakeplayers` does all of that. Its players walk, dig, build, fight and chat like people do; see [performance](20-performance.md).
