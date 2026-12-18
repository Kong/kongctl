# AI usage events have a bounded default

`kongctl get ai cost-management usage-events` stops after 100 events or
10 pages by default. Set `--limit 0` to retrieve the full history explicitly.
Results stream as pages arrive. Use `-o jsonl` to write one event per line.
