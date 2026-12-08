"""One browser per test process; every case still owns its context and server."""
import atexit
import time


class BrowserSession:
    def __init__(self, start=None):
        self.start = start
        self.driver = self.browser = self.engine = None
        self.timings = {}

    def get(self, engine):
        if engine not in ("chromium", "firefox", "webkit"):
            raise RuntimeError("Unknown browser engine: " + engine)
        if self.browser is not None:
            if engine != self.engine:
                raise RuntimeError("Run different browser engines in separate test processes")
            return self.driver, self.browser
        started = time.monotonic()
        if self.start is None:
            from playwright.sync_api import sync_playwright
            driver = sync_playwright().start()
        else:
            driver = self.start()
        try:
            browser = getattr(driver, engine).launch()
        except BaseException:
            driver.stop()
            raise
        self.driver, self.browser, self.engine = driver, browser, engine
        self.timings["launch_seconds"] = round(time.monotonic() - started, 6)
        return driver, browser

    def close(self):
        driver, browser = self.driver, self.browser
        self.driver = self.browser = self.engine = None
        started = time.monotonic()
        try:
            if browser is not None:
                browser.close()
        finally:
            if browser is not None:
                self.timings["browser_close_seconds"] = round(time.monotonic() - started, 6)
            started = time.monotonic()
            if driver is not None:
                driver.stop()
                self.timings["driver_stop_seconds"] = round(time.monotonic() - started, 6)


session = BrowserSession()
atexit.register(session.close)
