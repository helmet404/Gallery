from .base import Backend  # noqa: F401


def make_backend(settings):
    if settings.backend == "dummy":
        from .dummy import DummyBackend
        return DummyBackend(settings)
    from .clip import ClipBackend
    return ClipBackend(settings)
