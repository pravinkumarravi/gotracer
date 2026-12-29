package routes

import (
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/authhttp"
	"app/policies"
)

func Channels(channel *routing.Channels) {
	channel.PrivateRequest("org.{org}.positions", func(r *web.Request) (bool, error) {
		p, ok, err := authhttp.ResolvePrincipal(r)
		if err != nil || !ok {
			return false, err
		}
		return policies.CanAuthorizeChannel(p, "private-org."+r.PathValue("org")+".positions"), nil
	})

	channel.PrivateRequest("user.{user}.notifications", func(r *web.Request) (bool, error) {
		p, ok, err := authhttp.ResolvePrincipal(r)
		if err != nil || !ok {
			return false, err
		}
		return policies.CanAuthorizeChannel(p, "private-user."+r.PathValue("user")+".notifications"), nil
	})

	channel.PrivateRequest("group.{group}.positions", func(r *web.Request) (bool, error) {
		p, ok, err := authhttp.ResolvePrincipal(r)
		if err != nil || !ok {
			return false, err
		}
		return policies.CanAuthorizeChannel(p, "private-group."+r.PathValue("group")+".positions"), nil
	})
}
