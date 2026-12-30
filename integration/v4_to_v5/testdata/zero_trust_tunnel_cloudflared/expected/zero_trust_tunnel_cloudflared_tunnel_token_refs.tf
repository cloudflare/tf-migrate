# v5 moved the tunnel token from the resource to a data source. tf-migrate adds
# the data source next to the tunnel and points references at it.

resource "vault_generic_secret" "tunnel_token_ref" {
  path = "secret/tunnels/token"

  data_json = jsonencode({
    token = data.cloudflare_zero_trust_tunnel_cloudflared_token.minimal.token
  })
}
