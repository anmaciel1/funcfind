import app.handlers as h
from app.models import User as Account


def main():
    h.start()
    Account().promote()
    run(h.list_users)


def run(fn):
    return fn([])


if __name__ == "__main__":
    main()
