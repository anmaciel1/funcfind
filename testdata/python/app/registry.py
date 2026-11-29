HANDLERS = {}


def route(path):
    """Register the decorated function as the handler for path."""
    def wrap(fn):
        HANDLERS[path] = fn
        return fn
    return wrap
