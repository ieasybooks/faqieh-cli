# API contract fixture

`openapi.yml` is a versioned snapshot of Faqieh's public API contract. It includes
the stable operation IDs used by the CLI. The canonical document is maintained
with the API; the public copy is https://faqieh.com/api-docs/openapi.yml.

Tests serve this fixture and mock responses locally, so routine builds are
independent of the documentation server. The fixture is not embedded in the
executable. To test the currently published document, run `mise spec:check`.
After that check passes, copy `tmp/openapi.yml` here and commit the fixture update.

Keep existing operation IDs stable: changing an ID changes the command name.
