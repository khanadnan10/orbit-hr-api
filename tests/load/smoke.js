import http from "k6/http";
import { check, sleep } from "k6";

export const options = {
  stages: [
    { duration: "10s", target: 20 },
    { duration: "30s", target: 20 },
    { duration: "10s", target: 0 },
  ],
  thresholds: {
    http_req_failed: ["rate<0.01"],
    http_req_duration: ["p(95)<500"],
  },
};

const BASE_URL = __ENV.BASE_URL || "http://localhost:8080";
const TOKEN = __ENV.TOKEN || "";
const ORG_ID = __ENV.ORG_ID || "";

export default function () {
  const health = http.get(`${BASE_URL}/health`);
  check(health, { "health 200": (r) => r.status === 200 });

  if (TOKEN && ORG_ID) {
    const res = http.get(`${BASE_URL}/api/v1/employees`, {
      headers: {
        Authorization: `Bearer ${TOKEN}`,
        "X-Organization-Id": ORG_ID,
      },
    });
    check(res, { "employees 200": (r) => r.status === 200 });
  }
  sleep(0.1);
}
