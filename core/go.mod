module github.com/mistgate/mistgate-client/core

go 1.27.4

require (
	github.com/Microsoft/go-winio v0.6.2
	github.com/amnezia-vpn/amneziawg-go/v3 v3.1.20260828
	github.com/apernet/hysteria/core/v2 v2.12.3
	github.com/apernet/hysteria/extras/v2 v2.12.3
	github.com/apernet/quic-go v0.62.1-0.20260912175848-73339f7edbb9
	github.com/mistgate/mist v1.0.0-rc.2
	github.com/mistgate/mistgate-bypass v0.0.0-20261210115150-81cd8a94e944
	github.com/refraction-networking/utls v1.8.3-0.20261108164504-a13c59ffe98b
	github.com/xtls/reality v0.0.0-20261108101329-4bb46b2afd8b
	github.com/xtls/xray-core v1.260327.1-0.20261109052709-676eaf66f8f0
	go.yaml.in/yaml/v3 v3.0.5
	golang.org/x/net v0.62.0
	golang.org/x/sys v0.49.0
	golang.zx2c4.com/wireguard/windows v1.1.1
	gvisor.dev/gvisor v0.0.0-20260122175437-89a5d21be8f0
	masterdnsvpn-go v0.0.0-20261114144757-b996849db0c1
)

require (
	github.com/BurntSushi/toml v1.4.1-0.20240526193622-a339e1f7089c // indirect
	github.com/google/btree v1.1.3 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/juju/ratelimit v1.0.2 // indirect
	github.com/klauspost/compress v1.20.1 // indirect
	github.com/klauspost/cpuid/v2 v2.4.2 // indirect
	github.com/kr/pretty v0.3.1 // indirect
	github.com/miekg/dns v1.1.73 // indirect
	github.com/molecule-man/go-brrr v1.2.0 // indirect
	github.com/pires/go-proxyproto v0.16.0 // indirect
	github.com/quic-go/qpack v0.6.0 // indirect
	github.com/stretchr/objx v0.5.3 // indirect
	github.com/stretchr/testify v1.12.1 // indirect
	github.com/yuin/gopher-lua v1.1.2 // indirect
	go4.org/netipx v0.0.0-20231129151722-fdeea329fbba // indirect
	golang.org/x/crypto v0.58.0 // indirect
	golang.org/x/crypto/x509roots/fallback v0.0.0-20261020153306-9f2b28d4331a // indirect
	golang.org/x/exp v0.0.0-20240506185415-9bf2ced13842 // indirect
	golang.org/x/sync v0.24.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	golang.org/x/time v0.15.0 // indirect
	golang.zx2c4.com/wintun v0.0.0-20230126152724-0fa3db229ce2 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260817212433-ac3dfec99bb1 // indirect
	google.golang.org/grpc v1.85.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	layeh.com/gopher-luar v1.0.11 // indirect
	lukechampine.com/blake3 v1.4.1 // indirect
)

replace masterdnsvpn-go => github.com/Mistgate/MasterDnsVPN v0.0.0-20261201015347-cb8d620bacc6

replace github.com/xtls/xray-core => github.com/Mistgate/Xray-core v0.0.0-20261123133952-66e16d25229f
