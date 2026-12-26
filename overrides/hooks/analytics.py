"""Build the site with or without Google Analytics.

The GOOGLE_ANALYTICS_KEY environment variable is the switch (extra.analytics in
mkdocs.yml reads it). Without a key there's nothing to consent to, so the
analytics script, the feedback widget and the consent banner are all left out.
With a key, the footer gets a link that opens the banner again.
"""


def on_config(config):
    analytics = config.extra.get("analytics") or {}
    if analytics.get("property"):
        config.copyright += ' – <a href="#__consent">Change cookie settings</a>'
    else:
        config.extra.pop("analytics", None)
        config.extra.pop("consent", None)
    return config
