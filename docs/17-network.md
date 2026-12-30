# 17. Networking, Proxies, and Resource Packs

[Guide Contents](GUIDE.md)

## Behind a Proxy

Set `xbox-auth=off` in `server.properties` and specify the proxy address in `corelight.yml`:

```yaml
proxies: [127.0.0.1]
```

The backend port **must not be publicly accessible**; otherwise anyone can join using any name. Addresses in this list are trusted to report the player's IP and Xbox identity, so do not add unrelated addresses.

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
