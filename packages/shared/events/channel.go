package events

import (
	"crypto/md5"
	"fmt"
)

// ChannelID identifies one platform account of one tenant. It is derived, so the API and the connector agree without
// exchanging it and it survives disconnect and reconnect. SQL equivalent, used by backfills:
// md5(tenant_id || '|' || platform || '|' || account_id)::uuid. MD5 is only a stable name here, not a security measure.
func ChannelID(tenant, platform, account string) string {
	b := md5.Sum([]byte(tenant + "|" + platform + "|" + account))
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
