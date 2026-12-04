import { useEffect, useRef } from "react";
import * as echarts from "echarts/core";
import { LineChart } from "echarts/charts";
import {
  GridComponent,
  TooltipComponent,
  LegendComponent,
} from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";

echarts.use([
  LineChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  CanvasRenderer,
]);
export type ChartSeries = {
  name: string;
  values: [number, number | null][];
  color?: string;
};
export function Chart({
  series,
  percent = false,
  height = 240,
}: {
  series: ChartSeries[];
  percent?: boolean;
  height?: number;
}) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!ref.current) return;
    const chart = echarts.init(ref.current);
    chart.setOption({
      animation: false,
      color: ["#20b69c", "#7a83e8", "#efad56"],
      grid: { left: 48, right: 16, top: 32, bottom: 48 },
      legend: {
        bottom: 0,
        icon: "roundRect",
        itemWidth: 12,
        itemHeight: 4,
        textStyle: { color: "#7e8ba2", fontSize: 12 },
      },
      tooltip: {
        trigger: "axis",
        confine: true,
        backgroundColor: "#172235",
        borderColor: "#314056",
        textStyle: { color: "#eff4fb" },
        valueFormatter: (v: unknown) =>
          v == null
            ? "No data"
            : `${Number(v).toFixed(1)}${percent ? "%" : ""}`,
      },
      xAxis: {
        type: "time",
        axisLine: { lineStyle: { color: "#dbe3ed" } },
        axisLabel: { color: "#7e8ba2", hideOverlap: true },
        splitLine: { show: false },
      },
      yAxis: {
        type: "value",
        min: 0,
        max: percent ? 100 : undefined,
        axisLabel: {
          color: "#7e8ba2",
          formatter: percent ? "{value}%" : undefined,
        },
        splitLine: {
          lineStyle: { color: "rgba(136,155,179,.15)", type: "dashed" },
        },
      },
      series: series.map((s) => ({
        name: s.name,
        data: s.values,
        type: "line",
        symbol: "none",
        smooth: false,
        connectNulls: false,
        lineStyle: { width: 2, color: s.color },
        itemStyle: { color: s.color },
        areaStyle: series.length === 1 ? { opacity: 0.06 } : undefined,
      })),
    });
    const resize = new ResizeObserver(() => chart.resize());
    resize.observe(ref.current);
    return () => {
      resize.disconnect();
      chart.dispose();
    };
  }, [series, percent]);
  return (
    <div
      ref={ref}
      style={{ height, width: "100%" }}
      role="img"
      aria-label={`Historical chart: ${series.map((s) => s.name).join(", ")}`}
    />
  );
}
