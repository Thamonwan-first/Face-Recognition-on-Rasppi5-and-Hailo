import React, { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  BarElement,
  Tooltip,
  Filler,
  Legend,
} from 'chart.js';
import { Line, Bar } from 'react-chartjs-2';
import { api } from '../api';

ChartJS.register(
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  BarElement,
  Tooltip,
  Filler,
  Legend
);

const MAX_LIVE_POINTS = 60;
const TEMP_WARNING_THRESHOLD = 75;
const BANGKOK_TZ = 'Asia/Bangkok';

const VIEW_MODES = [
  { id: 'date', label: 'รายวัน (เลือกวัน)' },
  { id: 'daily7', label: 'สรุป 7 วัน' },
  { id: 'daily30', label: 'สรุป 30 วัน' },
];

function getTodayBangkokYMD() {
  return new Date().toLocaleDateString('en-CA', { timeZone: BANGKOK_TZ });
}

function toBangkokYMD(isoStr) {
  const date = parseUtcDate(isoStr);
  return date ? date.toLocaleDateString('en-CA', { timeZone: BANGKOK_TZ }) : '';
}

function shiftYMD(ymd, deltaDays) {
  const [y, m, d] = ymd.split('-').map(Number);
  if (!y || !m || !d) return ymd;
  const dt = new Date(Date.UTC(y, m - 1, d + deltaDays));
  return dt.toISOString().slice(0, 10);
}

function formatThaiDayLabel(ymd, includeYear = false) {
  if (!ymd) return '';
  const [y, m, d] = ymd.split('-').map(Number);
  if (!y || !m || !d) return ymd;
  const dt = new Date(Date.UTC(y, m - 1, d, 12, 0, 0));
  return dt.toLocaleDateString('th-TH', {
    timeZone: BANGKOK_TZ,
    day: 'numeric',
    month: 'short',
    ...(includeYear ? { year: 'numeric' } : {}),
  });
}

function parseUtcDate(isoStr) {
  if (!isoStr) return null;
  const normalized = isoStr.endsWith('Z') || isoStr.includes('+') ? isoStr : `${isoStr}Z`;
  const date = new Date(normalized);
  return Number.isNaN(date.getTime()) ? null : date;
}

function formatMetricLabel(isoStr) {
  const date = parseUtcDate(isoStr);
  if (!date) return '';
  return date.toLocaleTimeString('th-TH', {
    timeZone: BANGKOK_TZ,
    hour: '2-digit',
    minute: '2-digit',
  });
}

function getTempColor(temp) {
  if (temp == null) return '#0f172a';
  if (temp >= 80) return '#dc2626';
  if (temp >= 70) return '#d97706';
  return '#15803d';
}

function summarizePoints(points) {
  if (!points.length) {
    return { count: 0 };
  }
  let tempSum = 0;
  let tempCount = 0;
  let maxTemp = null;
  let latestTemp = null;
  let fpsSum = 0;
  let fpsCount = 0;
  let minFps = null;
  let latestFps = null;

  for (const p of points) {
    if (p.cpu_temp != null) {
      tempSum += p.cpu_temp;
      tempCount += 1;
      latestTemp = p.cpu_temp;
      if (maxTemp == null || p.cpu_temp > maxTemp) maxTemp = p.cpu_temp;
    }
    if (p.fps != null) {
      fpsSum += p.fps;
      fpsCount += 1;
      latestFps = p.fps;
      if (minFps == null || p.fps < minFps) minFps = p.fps;
    }
  }

  return {
    count: points.length,
    latest_cpu_temp: latestTemp,
    avg_cpu_temp: tempCount > 0 ? tempSum / tempCount : null,
    max_cpu_temp: maxTemp,
    latest_fps: latestFps,
    avg_fps: fpsCount > 0 ? fpsSum / fpsCount : null,
    min_fps: minFps,
  };
}

export default function DeviceMetricsModal({ device, onClose }) {
  const todayYMD = getTodayBangkokYMD();
  const [viewMode, setViewMode] = useState('date');
  const [selectedDate, setSelectedDate] = useState(todayYMD);
  const [livePoints, setLivePoints] = useState([]);

  const isDateMode = viewMode === 'date';
  const isDailyMode = viewMode === 'daily7' || viewMode === 'daily30';
  const dailyDays = viewMode === 'daily30' ? 30 : 7;
  const isViewingToday = isDateMode && selectedDate === todayYMD;

  const queryPath = useMemo(() => {
    if (!device?.id) return '';
    if (isDailyMode) return `/api/devices/${device.id}/metrics?view=daily&days=${dailyDays}`;
    return `/api/devices/${device.id}/metrics?date=${encodeURIComponent(selectedDate)}`;
  }, [device?.id, isDailyMode, selectedDate, dailyDays]);

  const shouldRefetch = isDailyMode || isViewingToday;

  const { data, isLoading, error } = useQuery({
    queryKey: ['device-metrics', device?.id, viewMode, isDateMode ? selectedDate : null],
    queryFn: () => api.get(queryPath),
    enabled: Boolean(device?.id && queryPath),
    refetchInterval: shouldRefetch ? 60000 : false,
  });

  // Fallback live append whenever DevicesPage 3s status polling updates device.last_seen
  useEffect(() => {
    if (!device?.id || !device.last_seen) return;
    if (device.cpu_temp == null && device.fps == null) return;

    const nextPoint = {
      cpu_temp: device.cpu_temp ?? null,
      fps: device.fps ?? null,
      outbox_pending: device.outbox_pending || 0,
      recorded_at: device.last_seen,
    };
    const nextMs = parseUtcDate(nextPoint.recorded_at)?.getTime() || 0;

    setLivePoints((prev) => {
      const lastMs = parseUtcDate(prev[prev.length - 1]?.recorded_at)?.getTime() || 0;
      if (nextMs <= lastMs) return prev;
      const updated = [...prev, nextPoint];
      return updated.length > MAX_LIVE_POINTS ? updated.slice(-MAX_LIVE_POINTS) : updated;
    });
  }, [device?.id, device?.last_seen, device?.cpu_temp, device?.fps, device?.outbox_pending]);

  // Listen for live SSE heartbeat updates
  useEffect(() => {
    if (!device?.id) return undefined;
    const handleLiveMetrics = (event) => {
      const payload = event.detail;
      if (!payload || payload.device_id !== device.id) return;
      if (payload.cpu_temp == null && payload.fps == null) return;

      const nextPoint = {
        cpu_temp: payload.cpu_temp ?? null,
        fps: payload.fps ?? null,
        outbox_pending: payload.outbox_pending || 0,
        recorded_at: payload.recorded_at || new Date().toISOString(),
      };
      const nextMs = parseUtcDate(nextPoint.recorded_at)?.getTime() || 0;

      setLivePoints((prev) => {
        const lastMs = parseUtcDate(prev[prev.length - 1]?.recorded_at)?.getTime() || 0;
        if (nextMs <= lastMs) {
          return prev;
        }
        const updated = [...prev, nextPoint];
        return updated.length > MAX_LIVE_POINTS ? updated.slice(-MAX_LIVE_POINTS) : updated;
      });
    };

    window.addEventListener('device:metrics', handleLiveMetrics);
    return () => window.removeEventListener('device:metrics', handleLiveMetrics);
  }, [device?.id]);

  const points = useMemo(() => {
    if (isDailyMode) return [];

    const base = data?.points || [];
    if (!isViewingToday) return base;

    const eligibleLive = livePoints.filter((p) => toBangkokYMD(p.recorded_at) === selectedDate);
    if (base.length === 0) return eligibleLive;

    const lastBaseMs = parseUtcDate(base[base.length - 1]?.recorded_at)?.getTime() || 0;
    const newerLive = eligibleLive.filter((p) => (parseUtcDate(p.recorded_at)?.getTime() || 0) > lastBaseMs);
    return newerLive.length > 0 ? [...base, ...newerLive] : base;
  }, [isDailyMode, isViewingToday, selectedDate, livePoints, data?.points]);

  const dailyRows = useMemo(() => (isDailyMode ? data?.daily || [] : []), [isDailyMode, data?.daily]);

  const summary = useMemo(() => {
    if (isDailyMode) return data?.summary || { count: 0 };
    if (!data?.summary?.count) {
      return isViewingToday ? summarizePoints(points) : { count: 0 };
    }
    if (!isViewingToday) {
      return data.summary;
    }
    const eligibleLive = livePoints.filter((p) => toBangkokYMD(p.recorded_at) === selectedDate);
    const liveSummary = summarizePoints(eligibleLive);
    const latestTemp = liveSummary.latest_cpu_temp ?? data.summary.latest_cpu_temp;
    const latestFPS = liveSummary.latest_fps ?? data.summary.latest_fps;
    const maxTemp =
      liveSummary.max_cpu_temp != null && (data.summary.max_cpu_temp == null || liveSummary.max_cpu_temp > data.summary.max_cpu_temp)
        ? liveSummary.max_cpu_temp
        : data.summary.max_cpu_temp;
    const minFPS =
      liveSummary.min_fps != null && (data.summary.min_fps == null || liveSummary.min_fps < data.summary.min_fps)
        ? liveSummary.min_fps
        : data.summary.min_fps;
    return {
      ...data.summary,
      latest_cpu_temp: latestTemp,
      latest_fps: latestFPS,
      max_cpu_temp: maxTemp,
      min_fps: minFPS,
    };
  }, [isDailyMode, isViewingToday, selectedDate, data?.summary, points, livePoints]);

  const { labels, tempData, fpsData, thresholdData } = useMemo(() => ({
    labels: points.map((p) => formatMetricLabel(p.recorded_at)),
    tempData: points.map((p) => (p.cpu_temp != null ? Number(p.cpu_temp.toFixed(1)) : null)),
    fpsData: points.map((p) => (p.fps != null ? Number(p.fps.toFixed(1)) : null)),
    thresholdData: points.map(() => TEMP_WARNING_THRESHOLD),
  }), [points]);

  const dailyChartData = useMemo(() => {
    const dayLabels = dailyRows.map((d) => formatThaiDayLabel(d.date));
    return {
      temp: {
        labels: dayLabels,
        datasets: [
          {
            label: 'อุณหภูมิเฉลี่ย (°C)',
            data: dailyRows.map((d) => (d.avg_cpu_temp != null ? Number(d.avg_cpu_temp.toFixed(1)) : null)),
            backgroundColor: 'rgba(251, 146, 60, 0.85)',
            borderColor: '#ea580c',
            borderWidth: 1,
            borderRadius: 4,
          },
          {
            label: 'อุณหภูมิสูงสุด (°C)',
            data: dailyRows.map((d) => (d.max_cpu_temp != null ? Number(d.max_cpu_temp.toFixed(1)) : null)),
            backgroundColor: 'rgba(220, 38, 38, 0.78)',
            borderColor: '#b91c1c',
            borderWidth: 1,
            borderRadius: 4,
          },
        ],
      },
      fps: {
        labels: dayLabels,
        datasets: [
          {
            label: 'FPS เฉลี่ย',
            data: dailyRows.map((d) => (d.avg_fps != null ? Number(d.avg_fps.toFixed(1)) : null)),
            backgroundColor: 'rgba(37, 99, 235, 0.82)',
            borderColor: '#1d4ed8',
            borderWidth: 1,
            borderRadius: 4,
          },
          {
            label: 'FPS ต่ำสุด',
            data: dailyRows.map((d) => (d.min_fps != null ? Number(d.min_fps.toFixed(1)) : null)),
            backgroundColor: 'rgba(147, 197, 253, 0.9)',
            borderColor: '#60a5fa',
            borderWidth: 1,
            borderRadius: 4,
          },
        ],
      },
    };
  }, [dailyRows]);

  if (!device) return null;

  const tempChartData = {
    labels,
    datasets: [
      {
        label: 'อุณหภูมิซีพียู (°C)',
        data: tempData,
        borderColor: '#ea580c',
        backgroundColor: 'rgba(234, 88, 12, 0.12)',
        fill: true,
        tension: 0.25,
        pointRadius: points.length <= 2 ? 4 : (points.length > 60 ? 0 : 2.5),
        pointHoverRadius: 5,
        spanGaps: true,
      },
      {
        label: `เกณฑ์เฝ้าระวัง (${TEMP_WARNING_THRESHOLD}°C)`,
        data: thresholdData,
        borderColor: '#dc2626',
        borderDash: [6, 4],
        borderWidth: 1.5,
        pointRadius: 0,
        fill: false,
      },
    ],
  };

  const fpsChartData = {
    labels,
    datasets: [
      {
        label: 'อัตราเฟรมเรตกล้อง (FPS)',
        data: fpsData,
        borderColor: '#2563eb',
        backgroundColor: 'rgba(37, 99, 235, 0.12)',
        fill: true,
        tension: 0.25,
        pointRadius: points.length <= 2 ? 4 : (points.length > 60 ? 0 : 2.5),
        pointHoverRadius: 5,
        spanGaps: true,
      },
    ],
  };

  const baseChartOptions = {
    responsive: true,
    maintainAspectRatio: false,
    interaction: { mode: 'index', intersect: false },
    plugins: {
      legend: {
        position: 'top',
        align: 'end',
        labels: { boxWidth: 12, font: { size: 12 } },
      },
    },
    scales: {
      x: {
        ticks: { maxTicksLimit: isDailyMode ? 12 : 8, font: { size: 11 } },
        grid: { display: false },
      },
    },
  };

  const tempChartOptions = {
    ...baseChartOptions,
    scales: {
      ...baseChartOptions.scales,
      y: {
        suggestedMin: 35,
        suggestedMax: 85,
        ticks: { callback: (val) => `${val}°C`, font: { size: 11 } },
      },
    },
  };

  const fpsChartOptions = {
    ...baseChartOptions,
    scales: {
      ...baseChartOptions.scales,
      y: {
        beginAtZero: true,
        suggestedMax: 30,
        ticks: { callback: (val) => `${val}`, font: { size: 11 } },
      },
    },
  };

  const latestTemp = isDailyMode ? summary.avg_cpu_temp : (summary.latest_cpu_temp ?? device.cpu_temp);
  const hasData = isDailyMode ? dailyRows.length > 0 : points.length > 0;

  return (
    <div
      style={{
        position: 'fixed',
        inset: 0,
        background: 'rgba(15, 23, 42, 0.55)',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        zIndex: 120,
        padding: '1rem',
      }}
      onClick={onClose}
    >
      <div
        className="login-card"
        style={{
          maxWidth: '820px',
          width: '100%',
          maxHeight: '90vh',
          overflowY: 'auto',
          padding: '1.5rem',
        }}
        onClick={(e) => e.stopPropagation()}
      >
        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            gap: '1rem',
            marginBottom: isDateMode ? '0.75rem' : '1rem',
            flexWrap: 'wrap',
          }}
        >
          <div>
            <h3 style={{ margin: 0, fontSize: '1.15rem' }}>
              สถิติการทำงานอุปกรณ์: {device.name || device.id}
            </h3>
            <span style={{ fontSize: '0.82rem', color: 'var(--text-muted)' }}>
              รหัสอุปกรณ์: {device.id}
            </span>
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: '0.4rem', flexWrap: 'wrap' }}>
            {VIEW_MODES.map((m) => {
              const active = viewMode === m.id;
              return (
                <button
                  key={m.id}
                  type="button"
                  onClick={() => setViewMode(m.id)}
                  style={{
                    padding: '0.35rem 0.7rem',
                    fontSize: '0.8rem',
                    borderRadius: '6px',
                    border: active ? '1px solid #2563eb' : '1px solid #cbd5e1',
                    background: active ? '#2563eb' : '#ffffff',
                    color: active ? '#ffffff' : '#334155',
                    fontWeight: active ? 600 : 500,
                    cursor: 'pointer',
                  }}
                >
                  {m.label}
                </button>
              );
            })}
            <button
              type="button"
              className="btn btn-secondary"
              style={{ padding: '0.35rem 0.85rem', fontSize: '0.8rem' }}
              onClick={onClose}
            >
              ปิด
            </button>
          </div>
        </div>

        {/* Date Picker Toolbar when in Date Mode */}
        {isDateMode && (
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: '0.75rem',
              flexWrap: 'wrap',
              background: '#f8fafc',
              border: '1px solid #e2e8f0',
              borderRadius: '8px',
              padding: '0.55rem 0.85rem',
              marginBottom: '1rem',
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', gap: '0.4rem', flexWrap: 'wrap' }}>
              <button
                type="button"
                onClick={() => setSelectedDate((d) => shiftYMD(d, -1))}
                style={{
                  padding: '0.3rem 0.65rem',
                  fontSize: '0.8rem',
                  borderRadius: '6px',
                  border: '1px solid #cbd5e1',
                  background: '#ffffff',
                  color: '#334155',
                  cursor: 'pointer',
                }}
              >
                ◀ วันก่อนหน้า
              </button>
              <input
                type="date"
                value={selectedDate}
                max={todayYMD}
                onChange={(e) => {
                  if (e.target.value) setSelectedDate(e.target.value);
                }}
                style={{
                  padding: '0.28rem 0.55rem',
                  fontSize: '0.84rem',
                  borderRadius: '6px',
                  border: '1px solid #cbd5e1',
                  background: '#ffffff',
                  color: '#0f172a',
                }}
              />
              <button
                type="button"
                disabled={selectedDate >= todayYMD}
                onClick={() => setSelectedDate((d) => (d < todayYMD ? shiftYMD(d, 1) : d))}
                style={{
                  padding: '0.3rem 0.65rem',
                  fontSize: '0.8rem',
                  borderRadius: '6px',
                  border: '1px solid #cbd5e1',
                  background: selectedDate >= todayYMD ? '#f1f5f9' : '#ffffff',
                  color: selectedDate >= todayYMD ? '#94a3b8' : '#334155',
                  cursor: selectedDate >= todayYMD ? 'not-allowed' : 'pointer',
                }}
              >
                วันถัดไป ▶
              </button>
            </div>
            <span style={{ fontSize: '0.82rem', color: '#475569' }}>
              วันที่ {formatThaiDayLabel(selectedDate, true)} (00:00 – 23:59 น.)
            </span>
          </div>
        )}

        {/* Summary Cards */}
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))',
            gap: '0.75rem',
            marginBottom: '1.25rem',
          }}
        >
          <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: '8px', padding: '0.75rem 1rem' }}>
            <div style={{ fontSize: '0.8rem', color: '#64748b' }}>
              {isDailyMode ? 'อุณหภูมิเฉลี่ยรวม' : 'อุณหภูมิล่าสุด'}
            </div>
            <div style={{ fontSize: '1.35rem', fontWeight: 700, color: getTempColor(latestTemp) }}>
              {latestTemp != null ? `${Number(latestTemp).toFixed(1)}°C` : '-'}
            </div>
            <div style={{ fontSize: '0.78rem', color: '#64748b' }}>
              {isDailyMode
                ? `มีข้อมูล ${dailyRows.length} วัน`
                : `เฉลี่ย ${summary.avg_cpu_temp != null ? `${summary.avg_cpu_temp.toFixed(1)}°C` : '-'}`}
            </div>
          </div>

          <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: '8px', padding: '0.75rem 1rem' }}>
            <div style={{ fontSize: '0.8rem', color: '#64748b' }}>อุณหภูมิสูงสุด</div>
            <div style={{ fontSize: '1.35rem', fontWeight: 700, color: getTempColor(summary.max_cpu_temp) }}>
              {summary.max_cpu_temp != null ? `${summary.max_cpu_temp.toFixed(1)}°C` : '-'}
            </div>
            <div style={{ fontSize: '0.78rem', color: '#64748b' }}>
              บันทึกแล้ว {summary.count || 0} จุดข้อมูล
            </div>
          </div>

          <div style={{ background: '#f8fafc', border: '1px solid #e2e8f0', borderRadius: '8px', padding: '0.75rem 1rem' }}>
            <div style={{ fontSize: '0.8rem', color: '#64748b' }}>อัตราเฟรมเรตเฉลี่ย</div>
            <div style={{ fontSize: '1.35rem', fontWeight: 700, color: '#2563eb' }}>
              {summary.avg_fps != null ? `${summary.avg_fps.toFixed(1)} FPS` : '-'}
            </div>
            <div style={{ fontSize: '0.78rem', color: '#64748b' }}>
              ต่ำสุด {summary.min_fps != null ? `${summary.min_fps.toFixed(1)} FPS` : '-'}
            </div>
          </div>
        </div>

        {isLoading && !hasData && (
          <p style={{ textAlign: 'center', color: 'var(--text-muted)', padding: '2rem 0' }}>
            กำลังโหลดข้อมูลสถิติ...
          </p>
        )}
        {error && !hasData && (
          <p style={{ textAlign: 'center', color: 'var(--danger)', padding: '1rem 0' }}>
            โหลดข้อมูลไม่สำเร็จ: {error.message}
          </p>
        )}

        {!isLoading && !error && !hasData && (
          <div
            style={{
              background: '#f8fafc',
              border: '1px dashed #cbd5e1',
              borderRadius: '8px',
              padding: '2rem 1rem',
              textAlign: 'center',
              color: '#64748b',
              fontSize: '0.9rem',
            }}
          >
            {isDateMode
              ? `ยังไม่มีข้อมูลสถิติในวันที่ ${formatThaiDayLabel(selectedDate, true)} (ระบบบันทึกอัตโนมัติทุก 1 นาทีเมื่ออุปกรณ์ออนไลน์)`
              : 'ยังไม่มีข้อมูลประวัติในช่วงเวลาที่เลือก ระบบจะบันทึกข้อมูลอัตโนมัติทุก 1 นาทีเมื่ออุปกรณ์ออนไลน์'}
          </div>
        )}

        {hasData && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '1.25rem' }}>
            {!isDailyMode && points.length === 1 && (
              <div
                style={{
                  background: '#eff6ff',
                  border: '1px solid #bfdbfe',
                  borderRadius: '8px',
                  padding: '0.6rem 0.9rem',
                  fontSize: '0.84rem',
                  color: '#1d4ed8',
                }}
              >
                มีข้อมูลเพียง 1 จุดในช่วงเวลาที่เลือก — เส้นกราฟจะเริ่มเชื่อมเมื่อมีข้อมูลอย่างน้อย 2 จุด (บันทึกทุก 1 นาที)
              </div>
            )}
            <div style={{ border: '1px solid #e2e8f0', borderRadius: '8px', padding: '0.9rem 1rem', background: '#ffffff' }}>
              <div style={{ fontWeight: 600, fontSize: '0.92rem', marginBottom: '0.5rem', color: '#1e293b' }}>
                {isDailyMode ? '1. อุณหภูมิซีพียูรายวัน (ค่าเฉลี่ย / สูงสุด)' : '1. อุณหภูมิซีพียู'}
              </div>
              <div style={{ height: '200px' }}>
                {isDailyMode ? (
                  <Bar data={dailyChartData.temp} options={tempChartOptions} />
                ) : (
                  <Line data={tempChartData} options={tempChartOptions} />
                )}
              </div>
            </div>

            <div style={{ border: '1px solid #e2e8f0', borderRadius: '8px', padding: '0.9rem 1rem', background: '#ffffff' }}>
              <div style={{ fontWeight: 600, fontSize: '0.92rem', marginBottom: '0.5rem', color: '#1e293b' }}>
                {isDailyMode ? '2. อัตราเฟรมเรตกล้องรายวัน (ค่าเฉลี่ย / ต่ำสุด)' : '2. อัตราเฟรมเรตกล้อง'}
              </div>
              <div style={{ height: '190px' }}>
                {isDailyMode ? (
                  <Bar data={dailyChartData.fps} options={fpsChartOptions} />
                ) : (
                  <Line data={fpsChartData} options={fpsChartOptions} />
                )}
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
