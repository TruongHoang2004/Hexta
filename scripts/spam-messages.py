#!/usr/bin/env python3
"""Sends signed Facebook Messenger webhooks to the Hexta connector to simulate many customers writing to a Page.

Messages enter the real pipeline (connector -> Kafka -> API ingress -> inbox -> bot/AI), so use it only against a
test tenant. Customers are fake PSIDs; the bot's replies are attempted through the real Graph API and fail there.
Stdlib only. Usage: scripts/spam-messages.sh --count 100 --rate 5   (see --help).
"""
import argparse, hashlib, hmac, json, os, random, sys, threading, time, urllib.request, urllib.error

QUESTIONS = [
    "Shop ơi áo thun basic còn size M màu trắng không?", "Quần jean slim size 32 giá bao nhiêu vậy?",
    "Giày sneaker trắng size 41 còn hàng không shop?", "Ốp lưng iPhone 15 màu đen còn không bạn?",
    "Tai nghe Bluetooth pin dùng được bao lâu?", "Balo laptop 15.6 inch có chống nước không?",
    "Ship về Đà Nẵng mất mấy ngày vậy shop?", "Phí ship bao nhiêu? Có freeship không?",
    "Mình muốn đặt 2 áo thun trắng size L.", "Cho mình đổi giày size 41 sang 40 được không?",
    "Shop có giảm giá khi mua nhiều không?", "Cho mình nói chuyện với nhân viên.",
    "Mình muốn khiếu nại đơn hàng bị giao trễ.", "Có thanh toán khi nhận hàng không ạ?",
    "Alo", "Shop còn mở cửa không?", "Giá tai nghe bao nhiêu vậy?", "Đơn của mình bao giờ giao vậy shop?",
]


def main():
    a = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    a.add_argument("--connector", default="http://connector:8091", help="connector base URL")
    a.add_argument("--page-id", required=True, help="Facebook Page ID of the connected connection")
    a.add_argument("--secret", default=os.environ.get("META_APP_SECRET", ""), help="Meta app secret (or env META_APP_SECRET)")
    a.add_argument("--count", type=int, default=50, help="total messages")
    a.add_argument("--rate", type=float, default=2, help="messages per second")
    a.add_argument("--customers", type=int, default=10, help="distinct fake customers (conversations)")
    a.add_argument("--text", help="fixed text instead of random questions")
    a.add_argument("--workers", type=int, default=8)
    a.add_argument("--customer-offset", type=int, default=0, help="shift fake customer IDs to start fresh conversations")
    o = a.parse_args()
    if not o.secret:
        sys.exit("missing app secret: set META_APP_SECRET or pass --secret")
    key = o.secret.strip().encode()
    run = format(random.getrandbits(32), "08x")
    url = o.connector.rstrip("/") + "/webhooks/facebook"
    stats = {"ok": 0, "fail": 0}
    lock = threading.Lock()
    sem = threading.Semaphore(o.workers)

    def send(seq):
        now = int(time.time() * 1000)
        text = o.text or random.choice(QUESTIONS)
        body = json.dumps({"object": "page", "entry": [{"id": o.page_id, "time": now, "messaging": [{
            "sender": {"id": f"9{o.customer_offset + seq % o.customers:09d}"}, "recipient": {"id": o.page_id}, "timestamp": now,
            "message": {"mid": f"m_spam_{run}_{seq}", "text": text}}]}]}).encode()
        sig = "sha256=" + hmac.new(key, body, hashlib.sha256).hexdigest()
        req = urllib.request.Request(url, body, {"Content-Type": "application/json", "X-Hub-Signature-256": sig})
        try:
            urllib.request.urlopen(req, timeout=10).read()
            good = True
        except (urllib.error.URLError, OSError):
            good = False
        with lock:
            stats["ok" if good else "fail"] += 1
        sem.release()

    start = time.time()
    for seq in range(o.count):
        time.sleep(max(0, start + seq / o.rate - time.time()))
        sem.acquire()
        threading.Thread(target=send, args=(seq,), daemon=True).start()
    for _ in range(o.workers):
        sem.acquire()
    print(f"run {run}: sent {o.count} in {time.time() - start:.1f}s, accepted {stats['ok']}, failed {stats['fail']}")


if __name__ == "__main__":
    main()
