"""A small class hierarchy: User inherits save() from Base."""


class Base:
    def save(self):
        self.validate()
        return True

    def validate(self):
        return True


class User(Base):
    def validate(self):
        return bool(self.name)

    def promote(self):
        self.save()
        return self
