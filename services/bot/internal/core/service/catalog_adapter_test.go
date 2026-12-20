package service

import (
	"github.com/TruongHoang2004/Hexta/services/bot/internal/infrastructure/coretools"
	"github.com/TruongHoang2004/Hexta/services/bot/internal/repository"
)

// The core tools client is the production catalog of the tool service.
var _ BotToolCatalog = (*coretools.Client)(nil)

// The bot database is the production source of decisions and playbook policies.
var (
	_ BotToolDecisions = (*repository.ToolStore)(nil)
	_ BotToolPolicies  = (*repository.ToolStore)(nil)
)
