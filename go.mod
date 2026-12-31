module corelight

go 1.26.0

require (
	github.com/CoreLightMc/BedrockData v0.0.0-20261229183705-118db35b005e
	github.com/CoreLightMc/BedrockProtocol v0.0.0-20261229162211-d6cfb566e17d
	github.com/df-mc/goleveldb v1.1.9
	github.com/google/uuid v1.6.0
	github.com/klauspost/compress v1.19.2
	github.com/sandertv/go-raknet v1.15.1
	github.com/tetratelabs/wazero v1.12.0
	golang.org/x/sys v0.47.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/go-jose/go-jose/v4 v4.1.9 // indirect
	github.com/pion/datachannel v1.6.4 // indirect
	github.com/pion/dtls/v4 v4.0.3 // indirect
	github.com/pion/interceptor v1.0.0-rc.1 // indirect
	github.com/pion/logging v0.2.4 // indirect
	github.com/pion/mdns/v2 v2.2.2 // indirect
	github.com/pion/randutil v0.1.0 // indirect
	github.com/pion/rtcp v1.2.20 // indirect
	github.com/pion/rtp v1.10.6 // indirect
	github.com/pion/sctp v1.12.1 // indirect
	github.com/pion/sdp/v3 v3.0.20 // indirect
	github.com/pion/srtp/v3 v3.1.3 // indirect
	github.com/pion/stun/v5 v5.0.0-rc.3 // indirect
	github.com/pion/transport/v5 v5.1.6 // indirect
	github.com/pion/turn/v6 v6.0.0-rc.1 // indirect
	github.com/wlynxg/anet v0.0.5 // indirect
	golang.org/x/crypto v0.48.0 // indirect
	golang.org/x/net v0.50.0 // indirect
	golang.org/x/time v0.14.0 // indirect
)

require (
	filippo.io/edwards25519 v1.2.0
	github.com/df-mc/go-nethernet v1.0.28-0.20261213210855-140327f78d50
	github.com/go-sql-driver/mysql v1.11.0
	github.com/golang/snappy v0.0.4 // indirect
	github.com/pion/ice/v5 v5.0.0-rc.9
	github.com/pion/webrtc/v5 v5.0.0-rc.5
)

// The MySQL driver asks for a newer one, but only for a part of it that isn't used here.
replace github.com/klauspost/compress => github.com/klauspost/compress v1.19.0
