package service

import "github.com/TruongHoang2004/Hexta/services/bot/internal/infrastructure/coretools"

// The core tools client is the production catalog of the tool service.
var _ BotToolCatalog = (*coretools.Client)(nil)
