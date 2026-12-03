def server_url(config, endpoint: str) -> str:
    if hasattr(config, "get_url"):
        return config.get_url(endpoint)
    return f"{config.server_url.rstrip('/')}{endpoint}"


def server_headers(config, *, json_content: bool = True) -> dict:
    if hasattr(config, "get_headers"):
        if json_content:
            return config.get_headers()
        return config.get_headers(json_content=False)

    headers = {"X-API-Key": config.api_key}
    if json_content:
        headers["Content-Type"] = "application/json"
    return headers


def ssl_verify(config):
    return getattr(config, "ssl_verify", False)
