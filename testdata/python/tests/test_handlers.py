from app.handlers import notify


def test_notify():
    assert notify() is None
