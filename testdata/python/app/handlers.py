import threading

from .models import User
from .registry import route


@route("/users")
def list_users(users):
    return [u.validate() for u in users]


def notify():
    pass


def start():
    t = threading.Thread(target=notify)
    hooks = {"notify": notify}
    t.start()
    return hooks


def get_hook():
    return notify


def make_user():
    return User()
