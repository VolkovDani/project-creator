package contracts

import (
	_ "embed"
	"encoding/json"
)

//go:embed gateway.json
var gatewayJSON []byte

type Gateway struct {
	Version                                int
	LoginPattern, UserHeader, SecretHeader string
}

func GatewayConfig() Gateway {
	var config Gateway
	if err := json.Unmarshal(gatewayJSON, &config); err != nil || config.Version != 1 || config.LoginPattern == "" || config.UserHeader == "" || config.SecretHeader == "" {
		panic("invalid gateway contract")
	}
	return config
}
