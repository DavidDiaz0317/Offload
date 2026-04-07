from pathlib import Path

Path("/offload/artifacts/outputs").mkdir(parents=True, exist_ok=True)
Path("/offload/artifacts/outputs/metrics.json").write_text(
    '{"job_id":"example-build-context","objective":0.5,"status":"succeeded","started_at":"2026-02-26T00:00:00Z","finished_at":"2026-02-26T00:00:01Z"}'
)
print("example build context completed")
