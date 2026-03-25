package channel

import (
	"maps"

	"github.com/freman/lofimixin/internal/config"
)

type Channel struct {
	ID                 string
	Name               string
	Description        string
	UpstreamURL        string
	Headers            map[string]string
	PassThroughHeaders *bool // nil = use global default
}

type Registry map[string]Channel

func NewRegistry(cfgChannels []config.ChannelConfig) Registry {
	r := make(Registry, len(cfgChannels))
	for _, cc := range cfgChannels {
		headers := make(map[string]string, len(cc.Headers))
		maps.Copy(headers, cc.Headers)
		r[cc.ID] = Channel{
			ID:                 cc.ID,
			Name:               cc.Name,
			Description:        cc.Description,
			UpstreamURL:        cc.UpstreamURL,
			Headers:            headers,
			PassThroughHeaders: cc.PassThroughHeaders,
		}
	}

	return r
}
