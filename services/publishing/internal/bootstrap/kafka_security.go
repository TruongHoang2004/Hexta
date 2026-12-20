package bootstrap

import (
	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	"github.com/TruongHoang2004/Hexta/services/publishing/config"
)

// kafkaSecurity resolves the optional SASL and TLS settings under kafka.* (prod/api.yaml expands them from
// KAFKA_SASL_* and KAFKA_TLS*). All empty keeps plaintext without authentication.
func kafkaSecurity(cfg *config.Config) (kafkatransport.Security, error) {
	return kafkatransport.NewSecurity(kafkatransport.Settings{
		Mechanism: cfg.Kafka.SASLMechanism,
		Username:  cfg.Kafka.SASLUsername,
		Password:  cfg.Kafka.SASLPassword,
		TLS:       cfg.Kafka.TLS,
		TLSCAFile: cfg.Kafka.TLSCAFile,
	})
}
