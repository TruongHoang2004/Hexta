package plugin

import "errors"

// Registry resolves platform behavior by name. Methods are safe on a nil registry, which knows no platform.
type Registry struct {
	plugins map[string]Plugin
	order   []string
}

// NewRegistry refuses duplicate platforms and any plugin that declares something it does not implement.
func NewRegistry(ps ...Plugin) (*Registry, error) {
	r := &Registry{plugins: map[string]Plugin{}}
	for _, p := range ps {
		if p == nil {
			return nil, errors.New("invalid plugin registration")
		}
		d := p.Describe()
		if d.Platform == "" || r.plugins[d.Platform] != nil {
			return nil, errors.New("invalid plugin registration")
		}
		if err := implements(p, d); err != nil {
			return nil, err
		}
		r.plugins[d.Platform] = p
		r.order = append(r.order, d.Platform)
	}
	return r, nil
}

func has[T any](p Plugin) bool { _, ok := p.(T); return ok }

func implements(p Plugin, d Descriptor) error {
	ok := true
	require := func(declared, implemented bool) { ok = ok && (!declared || implemented) }
	require(d.Webhook != WebhookNone, has[Webhook](p))
	require(d.Webhook == WebhookPerApp, has[AppOwner](p))
	require(d.Fetch, has[Fetcher](p))
	require(d.Messaging != nil, has[TextSender](p) && has[ConnectionValidator](p))
	require(d.Messaging != nil && len(d.Messaging.MediaKinds) > 0, has[MediaSender](p))
	require(d.Publishing != nil, has[Publisher](p))
	require(d.Auth == AuthOAuthCode, has[Provisioner](p) && has[AppOwner](p))
	require(d.Auth == AuthOAuthRefresh, has[Refresher](p))
	require(d.Auth == AuthStaticToken, has[BotProvisioner](p) && has[TokenFormat](p))
	require(d.Auth == AuthURLToken, has[URLBotProvisioner](p) && has[URLInput](p))
	if !ok {
		return ErrUnsupported
	}
	return nil
}

// Describe returns a registered platform, including a disabled one.
func (r *Registry) Describe(platform string) (Descriptor, bool) {
	if r == nil || r.plugins[platform] == nil {
		return Descriptor{}, false
	}
	return r.plugins[platform].Describe(), true
}

// Platforms lists the enabled platforms in registration order.
func (r *Registry) Platforms() []Descriptor {
	out := []Descriptor{}
	if r == nil {
		return out
	}
	for _, name := range r.order {
		if d := r.plugins[name].Describe(); !d.Disabled {
			out = append(out, d)
		}
	}
	return out
}

// enabled returns an enabled platform's plugin as T when its descriptor declares it.
func enabled[T any](r *Registry, platform string, declared func(Descriptor) bool) (T, error) {
	var none T
	d, ok := r.Describe(platform)
	if !ok || d.Disabled || !declared(d) {
		return none, ErrUnsupported
	}
	v, ok := r.plugins[platform].(T)
	if !ok {
		return none, ErrUnsupported
	}
	return v, nil
}

func (r *Registry) Webhook(platform string) (Webhook, error) {
	return enabled[Webhook](r, platform, func(d Descriptor) bool { return d.Webhook != WebhookNone })
}

func (r *Registry) Fetcher(platform string) (Fetcher, error) {
	return enabled[Fetcher](r, platform, func(d Descriptor) bool { return d.Fetch })
}

func (r *Registry) Publisher(platform string) (Publisher, error) {
	return enabled[Publisher](r, platform, func(d Descriptor) bool { return d.Publishing != nil })
}

func (r *Registry) Provisioner(platform string) (Provisioner, error) {
	return enabled[Provisioner](r, platform, func(d Descriptor) bool { return d.Auth == AuthOAuthCode })
}

func (r *Registry) TokenBots(platform string) (BotProvisioner, error) {
	return enabled[BotProvisioner](r, platform, func(d Descriptor) bool { return d.Auth == AuthStaticToken })
}

func (r *Registry) URLBots(platform string) (URLBotProvisioner, error) {
	return enabled[URLBotProvisioner](r, platform, func(d Descriptor) bool { return d.Auth == AuthURLToken })
}

// Inspector returns the platform's permission reader, if it has one.
func (r *Registry) Inspector(platform string) (Inspector, error) {
	return enabled[Inspector](r, platform, func(Descriptor) bool { return true })
}

// Senders maps each enabled messaging platform to its sender.
func (r *Registry) Senders() map[string]TextSender {
	out := map[string]TextSender{}
	for _, d := range r.Platforms() {
		if d.Messaging != nil {
			out[d.Platform] = r.plugins[d.Platform].(TextSender)
		}
	}
	return out
}

// Application returns the platform's app; zero when it has none.
func (r *Registry) Application(platform string) App {
	if r == nil {
		return App{}
	}
	if a, ok := r.plugins[platform].(AppOwner); ok {
		return a.Application()
	}
	return App{}
}

// ValidConnection applies the platform's rules; an unknown platform is invalid. Disabled platforms are included so
// their connections can still be paused or removed.
func (r *Registry) ValidConnection(platform string, c ConnectionConfig) bool {
	if r == nil {
		return false
	}
	v, ok := r.plugins[platform].(ConnectionValidator)
	return ok && v.ValidConnection(c)
}

// ValidToken and ValidInput check pasted authorization input for a platform.
func (r *Registry) ValidToken(platform, token string) bool {
	if r == nil {
		return false
	}
	v, ok := r.plugins[platform].(TokenFormat)
	return ok && v.ValidToken(token)
}

func (r *Registry) ValidInput(platform, rawURL, botID string) bool {
	if r == nil {
		return false
	}
	v, ok := r.plugins[platform].(URLInput)
	return ok && v.ValidInput(rawURL, botID)
}
