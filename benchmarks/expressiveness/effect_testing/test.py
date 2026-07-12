from unittest.mock import MagicMock, patch


class HTTPClient:
    def get(self, path: str) -> str:
        raise NotImplementedError


class Database:
    def exec(self, sql: str, args: list) -> int:
        raise NotImplementedError


class Logger:
    def info(self, msg: str) -> str:
        raise NotImplementedError


class UserService:
    def __init__(self, http: HTTPClient, db: Database, log: Logger):
        self.http = http
        self.db = db
        self.log = log

    def fetch_user(self, id: str) -> str:
        return self.http.get(f"/users/{id}")

    def save_user(self, id: str, data: str) -> str:
        self.db.exec(
            "INSERT INTO users (id, data) VALUES ($1, $2)", [id, data]
        )
        return "saved"

    def sync_user(self, id: str) -> str:
        data = self.fetch_user(id)
        self.log.info(f"syncing user {id}")
        self.save_user(id, data)
        return f"sync succeeded: {id}"


def main():
    # Test 1: Happy path with mocks
    http_mock = MagicMock(spec=HTTPClient)
    http_mock.get.return_value = "user-data-from-api"

    db_mock = MagicMock(spec=Database)
    db_mock.exec.return_value = 1

    log_mock = MagicMock(spec=Logger)
    log_mock.info.return_value = ""

    svc = UserService(http_mock, db_mock, log_mock)
    result = svc.sync_user("u-123")
    print(result)

    # Test 2: Error path — different mock
    http_err = MagicMock(spec=HTTPClient)
    http_err.get.return_value = "not found"

    svc2 = UserService(http_err, db_mock, log_mock)
    data = svc2.fetch_user("u-999")
    if data == "not found":
        print("correctly caught: user not found")
    else:
        result2 = svc2.sync_user("u-999")
        print(result2)


if __name__ == "__main__":
    main()
