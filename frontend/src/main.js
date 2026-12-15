import './style.css';

import {
    GetConfig,
    GetLang,
    GetVersion,
    SaveConfig,
    GetCities,
    GetState,
    GetUpdateInfo,
    DetectLocation,
    SetEnabled,
    SetManualTheme,
    SetLang,
    SetCloseTray,
    SetAutoStart,
    OpenRepository,
    OpenReleases,
    OpenLogsFolder,
    CheckForUpdate,
    DownloadUpdate,
    InstallUpdate,
} from '../wailsjs/go/main/App';
import {
    EventsOn,
    WindowMinimise,
    WindowToggleMaximise,
    WindowIsMaximised,
    WindowHide,
    Quit,
} from '../wailsjs/runtime/runtime';

/* ==========================================================================
   Auto Dark Mode — Liquid Glass UI (v2.0.0)
   The window is frameless and translucent; the title bar is drawn here and
   dragging is delegated to Wails (WM_NCLBUTTONDOWN/HTCAPTION), which keeps
   native Aero Snap working.
   ========================================================================== */

// --- i18n ----------------------------------------------------------------

const I18N = {
    en: {
        autoSwitch: 'Auto switching',
        autoSave: 'Auto-saved',
        saving: 'Saving…',
        schedule: 'Schedule',
        modeSolarShort: 'Sunrise / sunset',
        modeFixedShort: 'Fixed times',
        sunriseToLight: 'Sunrise → light',
        sunsetToDark: 'Sunset → dark',
        latitude: 'Latitude',
        longitude: 'Longitude',
        todayDaylight: 'Daylight today',
        darkDuration: 'Dark hours',
        lightDuration: 'Light hours',
        currentPeriod: 'Current period',
        nextSwitch: 'Next switch',
        notApplicable: 'Not scheduled',
        off: 'Off',
        manualOverride: 'Manual override',
        autoPausedUntil: 'Changed manually · auto switching paused until',
        autoPausedNoUntil: 'Changed manually · auto switching paused',
        pauseResumeHint: 'Until you resume',
        polarDay: 'Polar day',
        polarNight: 'Polar night',
        polarDayValue: 'Light all day',
        polarNightValue: 'Dark all day',
        labelDarkFrom: 'Dark from',
        labelLightFrom: 'Light from',
        location: 'Location',
        locAutoShort: 'Auto',
        locManualShort: 'Manual',
        locCityShort: 'City',
        locSource: 'Source',
        selectedCity: 'Selected',
        searchCity: 'Search city…',
        noCity: 'No matching city',
        activeLocation: 'Active: {source}',
        locManualInvalid: 'Enter a valid latitude (-90 to 90) and longitude (-180 to 180).',
        locCityMissing: 'Choose a city first.',
        locStillUsing: 'Location remains {source}.',
        detectNow: 'Detect now',
        detecting: 'Locating…',
        detectFailed: "Couldn't detect location",
        locatingPermission: 'Requesting location permission…',
        locatingGetting: 'Getting your location…',
        locatingIpDenied: 'Location permission denied — falling back to IP…',
        locatingIpFallback: 'Unable to get your location — falling back to IP…',
        general: 'General',
        themeOverride: 'Theme override',
        themeOverrideHint: 'Stays active until you choose Follow schedule.',
        themeAuto: 'Follow schedule',
        themeDark: 'Dark',
        themeLight: 'Light',
        language: 'Language',
        followSystem: 'Follow system',
        launchAtLogin: 'Launch at login',
        closeToTray: 'Minimize to tray on close',
        about: 'About',
        version: 'Version',
        repoLinks: 'Repository & updates',
        openRepo: 'GitHub repository',
        checkUpdates: 'Check for updates',
        openLogs: 'Open log folder',
        openReleases: 'Release page',
        updateTitle: 'Updates',
        updateAvailable: 'New version',
        updateLatest: 'Up to date',
        downloading: 'Downloading',
        updateReady: 'Ready to install',
        downloadInstall: 'Download & install',
        installRestart: 'Install & restart',
        installing: 'Installing…',
        updateFailed: 'Check failed',
        updateActionFailed: 'Update action failed',
        updateProgress: 'Update progress',
        autoUpdateCheck: 'Check for updates automatically',
        diagnostics: 'Diagnostic log',
        saved: 'Saved',
        saveFailed: "Couldn't save settings",
        toDark: 'Dark in',
        toLight: 'Light in',
        currentLight: 'Light mode',
        currentDark: 'Dark mode',
        statusCoords: 'Coordinates',
        sunrise: 'Sunrise',
        sunset: 'Sunset',
        srcAuto: 'Auto (GPS → IP)',
        srcManual: 'Manual',
        srcCity: 'City',
        srcGps: 'GPS',
        srcIp: 'IP',
        winMin: 'Minimize',
        winMax: 'Maximize',
        winRestore: 'Restore',
        winClose: 'Close',
        dismissError: 'Dismiss error',
        sunArc: 'Sun path chart',
        daylightH: 'h',
        daylightM: 'm',
        hours: 'h',
        minutes: 'min',
        nothingYet: '—',
    },
    zh: {
        autoSwitch: '自动切换',
        autoSave: '自动保存',
        saving: '正在保存…',
        schedule: '计划',
        modeSolarShort: '日出 / 日落',
        modeFixedShort: '固定时间',
        sunriseToLight: '日出 → 浅色',
        sunsetToDark: '日落 → 深色',
        latitude: '纬度',
        longitude: '经度',
        todayDaylight: '今日日照',
        darkDuration: '深色时长',
        lightDuration: '浅色时长',
        currentPeriod: '当前时段',
        nextSwitch: '下一次切换',
        notApplicable: '暂无计划',
        off: '已关闭',
        manualOverride: '手动覆盖中',
        autoPausedUntil: '已手动更改 · 自动切换暂停至',
        autoPausedNoUntil: '已手动更改 · 自动切换已暂停',
        pauseResumeHint: '等待手动恢复',
        polarDay: '极昼',
        polarNight: '极夜',
        polarDayValue: '全天浅色',
        polarNightValue: '全天深色',
        labelDarkFrom: '深色从',
        labelLightFrom: '浅色从',
        location: '位置',
        locAutoShort: '自动',
        locManualShort: '手动',
        locCityShort: '城市',
        locSource: '来源',
        selectedCity: '已选',
        searchCity: '搜索城市…',
        noCity: '没有匹配的城市',
        activeLocation: '生效中：{source}',
        locManualInvalid: '请填写有效纬度（-90 至 90）和经度（-180 至 180）。',
        locCityMissing: '请先选择一个城市。',
        locStillUsing: '位置仍为{source}。',
        detectNow: '立即探测',
        detecting: '定位中…',
        detectFailed: '无法获取当前位置',
        locatingPermission: '正在申请定位权限…',
        locatingGetting: '正在获取位置…',
        locatingIpDenied: '未授予定位权限，尝试通过 IP 确定位置…',
        locatingIpFallback: '无法获取当前位置，尝试通过 IP 确定位置…',
        general: '通用',
        themeOverride: '主题覆盖',
        themeOverrideHint: '选择“跟随计划”前会一直保持。',
        themeAuto: '跟随计划',
        themeDark: '深色',
        themeLight: '浅色',
        language: '语言',
        followSystem: '跟随系统',
        launchAtLogin: '开机自启动',
        closeToTray: '关闭时最小化到托盘',
        about: '关于',
        version: '版本',
        repoLinks: '仓库与更新',
        openRepo: 'GitHub 仓库',
        checkUpdates: '检查更新',
        openLogs: '打开日志目录',
        openReleases: '发布页',
        updateTitle: '更新',
        updateAvailable: '发现新版本',
        updateLatest: '已是最新版本',
        downloading: '正在下载',
        updateReady: '已下载，可安装',
        downloadInstall: '下载并安装',
        installRestart: '安装并重启',
        installing: '正在安装…',
        updateFailed: '检查失败',
        updateActionFailed: '更新操作失败',
        updateProgress: '更新进度',
        autoUpdateCheck: '自动检查更新',
        diagnostics: '诊断日志',
        saved: '已保存',
        saveFailed: '保存失败',
        toDark: '距离深色还有',
        toLight: '距离浅色还有',
        currentLight: '浅色模式',
        currentDark: '深色模式',
        statusCoords: '坐标',
        sunrise: '日出',
        sunset: '日落',
        srcAuto: '自动定位（GPS → IP）',
        srcManual: '手动',
        srcCity: '城市',
        srcGps: 'GPS',
        srcIp: 'IP',
        winMin: '最小化',
        winMax: '最大化',
        winRestore: '还原',
        winClose: '关闭',
        dismissError: '关闭错误提示',
        sunArc: '太阳路径图',
        daylightH: '小时',
        daylightM: '分',
        hours: '小时',
        minutes: '分钟',
        nothingYet: '—',
    },
};

let lang = 'en';
let cfg = null;
let cities = [];
let status = null;
let updateInfo = null;
let detecting = false;
let localError = null;
let dismissedErrorSig = null;
let lastBackendError = '';
let updateBusy = '';
let updateActionError = null;
let updateReqSeq = 0;
let updateEventEpoch = 0;
let stateReqSeq = 0;
let stateEventEpoch = 0;

function t(key, vars) {
    let text = (I18N[lang] && I18N[lang][key]) || I18N.en[key] || key;
    if (vars) {
        text = text.replace(/\{(\w+)\}/g, (_, name) =>
            (vars[name] === undefined || vars[name] === null) ? `{${name}}` : String(vars[name]));
    }
    return text;
}

function rawError(e) {
    const raw = typeof e === 'string' ? e : (e && typeof e.message === 'string' ? e.message : '');
    return raw.trim();
}

// --- helpers -------------------------------------------------------------

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));
const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1);

function systemLang() {
    const code = (navigator.languages && navigator.languages[0]) || navigator.language || 'en';
    return String(code).toLowerCase().startsWith('zh') ? 'zh' : 'en';
}

function fmtCoord(v, kind) {
    if (v === undefined || v === null || isNaN(v)) return '?';
    const d = Math.abs(v);
    const dir = kind === 'lat' ? (v >= 0 ? 'N' : 'S') : (v >= 0 ? 'E' : 'W');
    return d.toFixed(3) + '°' + dir;
}

function parseHM(s) {
    if (!s) return null;
    const m = /^(\d{1,2}):(\d{2})$/.exec(s);
    if (!m) return null;
    return { h: Number(m[1]), m: Number(m[2]) };
}

function minutesOfDay(s) {
    const hm = parseHM(s);
    return hm ? hm.h * 60 + hm.m : null;
}

function fmtDuration(ms) {
    const total = Math.max(0, Math.round(ms / 60000));
    const h = Math.floor(total / 60);
    const m = total % 60;
    if (lang === 'zh') {
        if (h <= 0) return `${m} 分钟`;
        if (m === 0) return `${h} 小时`;
        return `${h} 小时 ${m} 分`;
    }
    if (h <= 0) return `${m} min`;
    if (m === 0) return `${h} ${t('hours')}`;
    return `${h}${t('hours')} ${m}${t('minutes')}`;
}

function fmtClockHM(s) {
    return s || t('nothingYet');
}

function parseLocalDateTime(s) {
    const m = /^(\d{4})-(\d{2})-(\d{2}) (\d{2}):(\d{2})$/.exec(s || '');
    if (!m) return null;
    const date = new Date(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], 0, 0);
    return Number.isNaN(date.getTime()) ? null : date;
}

function fmtPauseUntil(s) {
    const d = parseLocalDateTime(s);
    if (!d) return s || t('nothingYet');
    const pad = (n) => String(n).padStart(2, '0');
    return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function fmtMinutes(mins) {
    const total = Math.max(0, Math.min(1440, Number(mins) || 0));
    const h = Math.floor(total / 60);
    const m = total % 60;
    return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`;
}

// --- theme / backdrop ----------------------------------------------------

function applyTheme(theme) {
    document.documentElement.dataset.theme = theme === 'light' ? 'light' : 'dark';
}

function applyBackdrop(kind) {
    document.documentElement.dataset.backdrop = kind === 'acrylic' ? 'acrylic' : 'none';
}

const lightPref = window.matchMedia('(prefers-color-scheme: light)');
if (lightPref.addEventListener) {
    lightPref.addEventListener('change', () => applyTheme(lightPref.matches ? 'light' : 'dark'));
}
applyTheme(lightPref.matches ? 'light' : 'dark');

// --- language ------------------------------------------------------------

function applyLanguage(effective) {
    if (effective && I18N[effective]) lang = effective;
    document.documentElement.lang = lang === 'zh' ? 'zh-CN' : 'en';

    $$('[data-i18n]').forEach((node) => { node.textContent = t(node.dataset.i18n); });
    $$('[data-i18n-placeholder]').forEach((node) => node.setAttribute('placeholder', t(node.dataset.i18nPlaceholder)));
    $$('[data-i18n-title]').forEach((node) => node.setAttribute('title', t(node.dataset.i18nTitle)));
    $$('[data-i18n-aria]').forEach((node) => node.setAttribute('aria-label', t(node.dataset.i18nAria)));

    const det = $('#detectBtnText');
    if (det) det.textContent = t(detecting ? 'detecting' : 'detectNow');

    // City labels differ per language: re-render, keeping the filter.
    const input = $('#cityInput');
    if (input) renderCityList(input.value);
    renderCityPicked();

    updateAutoSaveHints();
    updateLocDraftNote();
    renderHero();
    if (status) renderStatus();
    // The updater line is composed from translated fragments (not a plain
    // data-i18n node), so re-render it from the cached state on a language
    // change; otherwise it stayed in the previous language until the next
    // update event.
    if (updateInfo) renderUpdate(updateInfo);
    // Button labels may have changed width (zh vs en): re-measure the pills.
    requestAnimationFrame(layoutAllSegs);
}

// --- status rendering ----------------------------------------------------

function renderStatus() {
    if (!status) return;
    applyTheme(status.currentTheme);
    if (status.backdrop) applyBackdrop(status.backdrop);
    if (status.lang && status.lang !== lang) applyLanguage(status.lang);

    const themeSeg = segState.theme;
    const themeBusy = themeSeg && themeSeg.btns.some(isBusy);
    if (status.manualTheme && status.manualTheme !== (cfg && cfg.manualTheme) && !themeBusy) {
        if (cfg) cfg.manualTheme = status.manualTheme;
        setSeg('theme', ['auto', 'dark', 'light'].indexOf(status.manualTheme));
    }

    // A pushed state may be older than a setting request that is still in
    // flight. Do not roll a busy control back; its own success/failure path
    // will reconcile from the authoritative state.
    const syncCheck = (sel, key) => {
        const el = $(sel);
        if (!el || isBusy(el) || status[key] === undefined) return;
        el.checked = !!status[key];
        if (cfg) cfg[key] = !!status[key];
    };
    syncCheck('#enabled', 'enabled');
    syncCheck('#autoStart', 'autoStart');
    syncCheck('#closeTray', 'closeToTray');

    // Badge
    const dark = status.currentTheme === 'dark';
    const badge = $('#themeBadge');
    badge.classList.toggle('is-dark', dark);
    $('#themeBadgeText').textContent = dark ? t('currentDark') : t('currentLight');

    // Schedule read-outs
    $('#schRise').textContent = fmtClockHM(status.sunrise);
    $('#schSet').textContent = fmtClockHM(status.sunset);
    const rise = minutesOfDay(status.sunrise);
    const set = minutesOfDay(status.sunset);
    const dayLen = (rise !== null && set !== null) ? (set - rise + 1440) % 1440 : 0;
    const polar = status.polar === 'day' || status.polar === 'night';
    $('#daylight').textContent = polar
        ? t(status.polar === 'day' ? 'polarDay' : 'polarNight')
        : (dayLen > 0
            ? `${Math.floor(dayLen / 60)} ${t('daylightH')} ${String(dayLen % 60).padStart(2, '0')} ${t('daylightM')}`
            : t('nothingYet'));

    // Location read-outs
    const loc = status.location || {};
    $('#locSourceVal').textContent = loc.source ? t('src' + cap(loc.source)) : t('nothingYet');
    $('#locCoordsVal').textContent = loc.error
        ? loc.error
        : (loc.lat !== undefined ? `${fmtCoord(loc.lat, 'lat')}, ${fmtCoord(loc.lon, 'lon')}` : t('nothingYet'));
    if ($('#locHint')) {
        $('#locHint').textContent = loc.source
            ? t('activeLocation', { source: t('src' + cap(loc.source)) })
            : '';
    }

    updateLocDraftNote();
    renderErrorBanner();
    renderHero();
}

function renderHero() {
    if (!status) return;

    const now = new Date();
    const mode = status.mode || (cfg && cfg.mode) || 'solar';
    document.documentElement.dataset.mode = mode;

    // Countdown / auto-switching state. nextTarget is the actual theme of the
    // next scheduled boundary; it must not be derived by inverting the current
    // theme (manual overrides and paused schedules make that wrong).
    let cdLabel = t('nextSwitch');
    let cdValue = t('notApplicable');
    let cdResolved = false;
    if (status.autoPaused) {
        cdResolved = true;
        if (status.pauseUntil) {
            cdLabel = t('autoPausedUntil');
            cdValue = fmtPauseUntil(status.pauseUntil);
        } else {
            cdLabel = t('autoPausedNoUntil');
            cdValue = t('pauseResumeHint');
        }
    } else if (!status.enabled) {
        cdResolved = true;
        cdLabel = t('autoSwitch');
        cdValue = t('off');
    } else if (status.manualTheme && status.manualTheme !== 'auto') {
        cdResolved = true;
        cdLabel = t('manualOverride');
        cdValue = status.manualTheme === 'dark' ? t('themeDark') : t('themeLight');
    } else if (status.nextTransition && (status.nextTarget === 'dark' || status.nextTarget === 'light')) {
        const target = parseLocalDateTime(status.nextTransition);
        if (target) {
            cdResolved = true;
            cdLabel = status.nextTarget === 'light' ? t('toLight') : t('toDark');
            cdValue = fmtDuration(target - now);
        }
    }
    if (!cdResolved && (status.polar === 'day' || status.polar === 'night')) {
        cdLabel = status.polar === 'day' ? t('polarDay') : t('polarNight');
        cdValue = status.polar === 'day' ? t('polarDayValue') : t('polarNightValue');
    }
    $('#cdLabel').textContent = cdLabel;
    $('#cdValue').textContent = cdValue;

    // Chips are built with DOM APIs: these strings come from backend state and
    // must never be parsed as HTML (a local config edit could reach the Wails
    // bridge through an innerHTML sink).
    const chips = [];
    const addChip = (key, value) => {
        const chip = document.createElement('span');
        chip.className = 'chip';
        chip.append(document.createTextNode(t(key) + ' '));
        const strong = document.createElement('b');
        strong.textContent = value;
        chip.append(strong);
        chips.push(chip);
    };
    if (mode === 'solar') {
        addChip('sunrise', fmtClockHM(status.sunrise));
        addChip('sunset', fmtClockHM(status.sunset));
    } else {
        addChip('labelDarkFrom', status.darkStart || '19:00');
        addChip('labelLightFrom', status.lightStart || '07:00');
    }
    const loc = status.location || {};
    if (loc.source) addChip('locSource', t('src' + cap(loc.source)));
    if (loc.lat !== undefined && loc.lat !== null && !loc.error) {
        addChip('statusCoords', `${fmtCoord(loc.lat, 'lat')}, ${fmtCoord(loc.lon, 'lon')}`);
    }
    $('#heroChips').replaceChildren(...chips);

    // Sun arc (solar) / timeline (fixed). The solar day may wrap local
    // midnight (a far-away location seen from this clock), so both the day
    // and the night interval are computed modulo 24h.
    const rise = minutesOfDay(status.sunrise);
    const set = minutesOfDay(status.sunset);
    if (mode === 'solar' && rise !== null && set !== null && rise !== set) {
        const nowMin = now.getHours() * 60 + now.getMinutes() + now.getSeconds() / 60;
        const dayLen = (set - rise + 1440) % 1440;
        const sinceRise = (nowMin - rise + 1440) % 1440;
        const night = sinceRise >= dayLen;

        let p;
        if (!night) {
            p = dayLen > 0 ? sinceRise / dayLen : 0;
        } else {
            const nightLen = 1440 - dayLen;
            const sinceSet = (nowMin - set + 1440) % 1440;
            p = nightLen > 0 ? sinceSet / nightLen : 0;
        }
        p = Math.max(0, Math.min(1, p));

        const cx = 180, rx = 162, ry = 96, baseY = 112;
        const ang = Math.PI * p;
        const x = cx - rx * Math.cos(ang);
        const y = baseY - ry * Math.sin(ang);

        // The sun sits at the ellipse's parametric angle pi*p, but the lit
        // path is drawn by ARC LENGTH. On an ellipse those two are not
        // proportional, so using (totalLength * p) made the line overshoot
        // the sun in the morning and fall short in the afternoon. Integrate
        // the ellipse arc up to that angle so both end at the same point.
        const arcLengthAt = (t) => {
            const N = 240;
            const step = (Math.PI * t) / N;
            let s = 0;
            for (let i = 0; i < N; i++) {
                const a = step * (i + 0.5);
                s += Math.hypot(rx * Math.sin(a), ry * Math.cos(a)) * step;
            }
            return s;
        };

        document.documentElement.dataset.night = night ? '1' : '0';

        const sun = $('#arcSun');
        const halo = $('#arcHalo');
        const moon = $('#arcMoonG');
        if (night) {
            if (sun) sun.style.display = 'none';
            if (halo) halo.style.display = 'none';
            if (moon) {
                moon.style.display = '';
                moon.setAttribute('transform', `translate(${x.toFixed(2)} ${y.toFixed(2)})`);
            }
        } else {
            if (sun) {
                sun.style.display = '';
                sun.setAttribute('cx', x.toFixed(2));
                sun.setAttribute('cy', y.toFixed(2));
                sun.setAttribute('fill', '#FFD166');
                sun.setAttribute('r', '5.5');
            }
            if (halo) {
                halo.style.display = '';
                halo.setAttribute('cx', x.toFixed(2));
                halo.setAttribute('cy', y.toFixed(2));
            }
            if (moon) moon.style.display = 'none';
        }

        const prog = $('#arcProg');
        if (prog) {
            prog.style.display = '';
            const len = prog.getTotalLength ? prog.getTotalLength() : 500;
            // Stop the lit segment at the icon's edge instead of its centre:
            // a line running into the disc (and through the crescent's notch)
            // looked like it impaled the sun/moon.
            const gap = night ? 14 : 11;
            const fullArc = arcLengthAt(1) || 1;
            const drawn = Math.max(0, (arcLengthAt(p) / fullArc) * len - gap);
            prog.style.strokeDasharray = len;
            prog.style.strokeDashoffset = len - drawn;
            prog.style.strokeLinecap = 'round';
            prog.style.stroke = night ? 'url(#arcGradNight)' : 'url(#arcGrad)';
        }

        // Labels follow the same direction as the arc.
        const leftLbl = $('#arcLeftLabel');
        const rightLbl = $('#arcRightLabel');
        if (night) {
            leftLbl.textContent = t('sunset');
            leftLbl.dataset.i18n = 'sunset';
            rightLbl.textContent = t('sunrise');
            rightLbl.dataset.i18n = 'sunrise';
            $('#arcLeftTime').textContent = fmtClockHM(status.sunset);
            $('#arcRightTime').textContent = fmtClockHM(status.sunrise);
        } else {
            leftLbl.textContent = t('sunrise');
            leftLbl.dataset.i18n = 'sunrise';
            rightLbl.textContent = t('sunset');
            rightLbl.dataset.i18n = 'sunset';
            $('#arcLeftTime').textContent = fmtClockHM(status.sunrise);
            $('#arcRightTime').textContent = fmtClockHM(status.sunset);
        }
    } else if (mode === 'solar') {
        // No drawable daylight span: clear any previous sun/moon/progress so a
        // failed or changed location never leaves stale art on screen.
        delete document.documentElement.dataset.night;
        ['#arcSun', '#arcHalo', '#arcMoonG', '#arcProg'].forEach((sel) => {
            const el = $(sel);
            if (el) el.style.display = 'none';
        });
        const leftLbl = $('#arcLeftLabel');
        const rightLbl = $('#arcRightLabel');
        const leftTime = $('#arcLeftTime');
        const rightTime = $('#arcRightTime');
        if (status.polar === 'day' || status.polar === 'night') {
            if (leftLbl) {
                leftLbl.textContent = t(status.polar === 'day' ? 'polarDay' : 'polarNight');
                delete leftLbl.dataset.i18n;
            }
            if (rightLbl) {
                rightLbl.textContent = '';
                delete rightLbl.dataset.i18n;
            }
            if (leftTime) leftTime.textContent = '';
            if (rightTime) rightTime.textContent = '';
        } else {
            if (leftLbl) {
                leftLbl.textContent = t('sunrise');
                leftLbl.dataset.i18n = 'sunrise';
            }
            if (rightLbl) {
                rightLbl.textContent = t('sunset');
                rightLbl.dataset.i18n = 'sunset';
            }
            if (leftTime) leftTime.textContent = fmtClockHM(status.sunrise);
            if (rightTime) rightTime.textContent = fmtClockHM(status.sunset);
        }
    }

    // Fixed-time timeline
    if (mode === 'fixed') {
        const darkStart = minutesOfDay(status.darkStart || '19:00') ?? 19 * 60;
        const lightStart = minutesOfDay(status.lightStart || '07:00') ?? 7 * 60;
        const bar = $('#tlBar');
        if (bar) {
            const stops = [];
            if (lightStart < darkStart) {
                stops.push(`#2b3040 0%`, `#2b3040 ${(lightStart / 14.4).toFixed(2)}%`);
                stops.push(`#ffd166 ${(lightStart / 14.4).toFixed(2)}%`, `#ffd166 ${(darkStart / 14.4).toFixed(2)}%`);
                stops.push(`#2b3040 ${(darkStart / 14.4).toFixed(2)}%`, `#2b3040 100%`);
            } else {
                stops.push(`#ffd166 0%`, `#ffd166 ${(darkStart / 14.4).toFixed(2)}%`);
                stops.push(`#2b3040 ${(darkStart / 14.4).toFixed(2)}%`, `#2b3040 ${(lightStart / 14.4).toFixed(2)}%`);
                stops.push(`#ffd166 ${(lightStart / 14.4).toFixed(2)}%`, `#ffd166 100%`);
            }
            bar.style.background = `linear-gradient(90deg, ${stops.join(', ')})`;
        }
        const nowMin = now.getHours() * 60 + now.getMinutes();
        const nowEl = $('#tlNow');
        if (nowEl) nowEl.style.left = ((nowMin / 1440) * 100).toFixed(2) + '%';
        // The four evenly spaced ticks show real clock positions for the bar
        // (0%, 33%, 66%, 100%), not fixed 07:00/13:00/19:00/01:00 labels.
        $$('.timeline .ticks .tick').forEach((el, i) => {
            el.textContent = fmtMinutes(i * 480);
        });

        // Keep the card's height stable across panes: the fixed pane shows the
        // same number of rows as the solar one, with the two durations.
        const darkLen = ((lightStart - darkStart) + 1440) % 1440;
        const lightLen = 1440 - darkLen;
        const fmtLen = (mins) => `${Math.floor(mins / 60)} ${t('hours')} ${mins % 60} ${t('minutes')}`;
        if ($('#fixedDarkDur')) $('#fixedDarkDur').textContent = fmtLen(darkLen);
        if ($('#fixedLightDur')) $('#fixedLightDur').textContent = fmtLen(lightLen);
    }

    // Current period line
    const cur = $('#curPeriod');
    if (cur) {
        const period = status.currentTheme === 'dark' ? t('currentDark') : t('currentLight');
        cur.textContent = period;
    }
}

// --- form ----------------------------------------------------------------

function renderForm() {
    if (!cfg) return;
    $('#enabled').checked = !!cfg.enabled;
    $('#autoStart').checked = !!cfg.autoStart;
    $('#closeTray').checked = cfg.closeToTray === true;
    if ($('#autoUpdateCheck')) $('#autoUpdateCheck').checked = cfg.autoUpdateCheck !== false;

    const mode = cfg.mode === 'fixed' ? 'fixed' : 'solar';
    setSeg('mode', mode === 'solar' ? 0 : 1);
    showPane('mode', mode);

    const src = cfg.locationSource || 'auto';
    const srcIdx = ['auto', 'manual', 'city'].indexOf(src);
    setSeg('loc', srcIdx < 0 ? 0 : srcIdx);
    showPane('loc', srcIdx < 0 ? 'auto' : src);

    $('#darkStart').value = cfg.darkStart || '19:00';
    $('#lightStart').value = cfg.lightStart || '07:00';
    $('#lat').value = (typeof cfg.lat === 'number' && Number.isFinite(cfg.lat)) ? String(cfg.lat) : '';
    $('#lon').value = (typeof cfg.lon === 'number' && Number.isFinite(cfg.lon)) ? String(cfg.lon) : '';

    const langVal = cfg.lang || '';
    $('#lang').value = (langVal === 'en' || langVal === 'zh') ? langVal : '';

    const manual = cfg.manualTheme || 'auto';
    setSeg('theme', ['auto', 'dark', 'light'].indexOf(manual));

    renderCityPicked();
    updateLocDraftNote();
}

function activeLocationSource() {
    return (cfg && cfg.locationSource) ||
        (status && status.location && status.location.source) || 'auto';
}

function readLocationDraft() {
    const source = segValue('loc') || (cfg && cfg.locationSource) || 'auto';
    if (source === 'manual') {
        const latRaw = ($('#lat').value || '').trim();
        const lonRaw = ($('#lon').value || '').trim();
        const lat = latRaw === '' ? NaN : Number(latRaw);
        const lon = lonRaw === '' ? NaN : Number(lonRaw);
        const latOk = Number.isFinite(lat) && lat >= -90 && lat <= 90;
        const lonOk = Number.isFinite(lon) && lon >= -180 && lon <= 180;
        return {
            source, valid: latOk && lonOk, lat, lon, city: '',
            invalidFields: { lat: !latOk, lon: !lonOk },
            reasonKey: (latOk && lonOk) ? '' : 'locManualInvalid',
        };
    }
    if (source === 'city') {
        const city = ($('#cityPicked') && $('#cityPicked').dataset.city) || '';
        return {
            source, valid: !!city, lat: 0, lon: 0, city,
            invalidFields: { city: !city },
            reasonKey: city ? '' : 'locCityMissing',
        };
    }
    return { source: 'auto', valid: true, lat: 0, lon: 0, city: '', invalidFields: {} };
}

// The visible location tab may be an uncommitted draft. Never let an invalid
// draft leak into SaveConfig via an unrelated setting: the payload keeps the
// last effective backend source until the selected source validates.
function updateLocDraftNote() {
    const note = $('#locDraftNote');
    const draft = readLocationDraft();
    const latEl = $('#lat');
    const lonEl = $('#lon');
    const cityEl = $('#cityInput');
    if (latEl) latEl.setAttribute('aria-invalid', draft.invalidFields.lat ? 'true' : 'false');
    if (lonEl) lonEl.setAttribute('aria-invalid', draft.invalidFields.lon ? 'true' : 'false');
    if (cityEl) cityEl.setAttribute('aria-invalid', draft.invalidFields.city ? 'true' : 'false');
    if (!note) return draft;
    if (!draft.valid) {
        const activeSource = activeLocationSource();
        const activeLabel = t('src' + cap(activeSource));
        note.textContent = `${t(draft.reasonKey)} ${t('locStillUsing', { source: activeLabel })}`;
        note.hidden = false;
    } else {
        note.textContent = '';
        note.hidden = true;
    }
    return draft;
}

function buildConfigForSave() {
    const c = Object.assign({}, cfg || {});
    const draft = readLocationDraft();
    c.autoUpdateCheck = $('#autoUpdateCheck') ? $('#autoUpdateCheck').checked : (c.autoUpdateCheck !== false);
    c.mode = segValue('mode') || c.mode || 'solar';
    c.darkStart = $('#darkStart').value || '19:00';
    c.lightStart = $('#lightStart').value || '07:00';
    if (draft.valid) {
        c.locationSource = draft.source;
        if (draft.source === 'manual') {
            c.lat = draft.lat;
            c.lon = draft.lon;
            c.city = '';
        } else if (draft.source === 'city') {
            c.lat = 0;
            c.lon = 0;
            c.city = draft.city;
        } else {
            c.lat = 0;
            c.lon = 0;
            c.city = '';
        }
    } else {
        c.locationSource = (cfg && cfg.locationSource) || 'auto';
        c.lat = (cfg && typeof cfg.lat === 'number') ? cfg.lat : 0;
        c.lon = (cfg && typeof cfg.lon === 'number') ? cfg.lon : 0;
        c.city = (cfg && typeof cfg.city === 'string') ? cfg.city : '';
    }

    // Immediate bindings own these fields. SaveConfig snapshots the committed
    // values so an in-flight SaveConfig can never overwrite a newer toggle or
    // theme with a stale checkbox/segment read from the DOM.
    c.enabled = cfg ? !!cfg.enabled : $('#enabled').checked;
    c.autoStart = cfg ? !!cfg.autoStart : $('#autoStart').checked;
    c.closeToTray = cfg ? cfg.closeToTray === true : $('#closeTray').checked;
    c.lang = (cfg && typeof cfg.lang === 'string') ? cfg.lang : '';
    c.manualTheme = (cfg && cfg.manualTheme) || 'auto';
    return c;
}

// --- serialized UI mutations ---------------------------------------------

let commitChain = Promise.resolve();

function enqueueCommit(task) {
    const run = commitChain.then(task, task);
    commitChain = run.catch(() => {});
    return run;
}

const busyDepth = new WeakMap();
const busyFocused = new WeakMap();

function toControlList(control) {
    if (!control) return [];
    return Array.isArray(control) ? control.filter(Boolean) : [control];
}

function setBusy(control, busy) {
    toControlList(control).forEach((el) => {
        const depth = busyDepth.get(el) || 0;
        if (busy) {
            if (depth === 0) {
                busyFocused.set(el, document.activeElement === el);
                el.disabled = true;
                el.setAttribute('aria-busy', 'true');
            }
            busyDepth.set(el, depth + 1);
            return;
        }
        const next = Math.max(0, depth - 1);
        if (next > 0) {
            busyDepth.set(el, next);
            return;
        }
        busyDepth.delete(el);
        el.disabled = false;
        el.removeAttribute('aria-busy');
        const wasFocused = busyFocused.get(el);
        busyFocused.delete(el);
        if (wasFocused) {
            requestAnimationFrame(() => {
                if (!el.isConnected || el.disabled) return;
                const active = document.activeElement;
                if (!active || active === document.body) el.focus({ preventScroll: true });
            });
        }
    });
}

function isBusy(el) {
    return !!el && busyDepth.has(el);
}

let saveQueued = false;
let saveJobsOpen = 0;
let pendingSaveControls = new Set();

function updateAutoSaveHints() {
    $$('.autosave-hint').forEach((el) => {
        el.textContent = t(saveJobsOpen > 0 ? 'saving' : 'autoSave');
    });
    document.documentElement.classList.toggle('is-saving', saveJobsOpen > 0);
}

function queueSave(control, opts = {}) {
    if (opts.fromLocation) {
        const draft = updateLocDraftNote();
        if (!draft.valid) return false;
    }
    toControlList(control).forEach((el) => {
        if (pendingSaveControls.has(el)) return;
        pendingSaveControls.add(el);
        setBusy(el, true);
    });
    if (!saveQueued) {
        saveQueued = true;
        saveJobsOpen++;
        updateAutoSaveHints();
        enqueueCommit(runQueuedSaveJob).catch((e) => console.error('save queue failed', e));
    } else {
        updateAutoSaveHints();
    }
    return true;
}

async function runQueuedSaveJob() {
    saveQueued = false;
    const controls = Array.from(pendingSaveControls);
    pendingSaveControls.clear();
    let ok = false;
    try {
        const snapshot = buildConfigForSave();
        await SaveConfig(snapshot);
        cfg = snapshot;
        ok = true;
        clearLocalError('save');
        toast(t('saved'));
        updateLocDraftNote();
    } catch (e) {
        console.error('SaveConfig failed', e);
        setLocalError('save', 'saveFailed', e);
        await reloadFromBackend();
    } finally {
        controls.forEach((el) => setBusy(el, false));
        saveJobsOpen = Math.max(0, saveJobsOpen - 1);
        updateAutoSaveHints();
        if (ok) await refreshState();
        renderErrorBanner();
    }
}

// --- segments / combo ----------------------------------------------------

const segState = {};

function setupSeg(name, onChange) {
    const seg = document.querySelector(`[data-seg="${name}"]`);
    if (!seg) return;
    const btns = $$(`.seg__btn`, seg);
    seg.style.setProperty('--n', btns.length);
    segState[name] = { seg, btns };
    const initial = btns.findIndex((b) => b.classList.contains('is-on'));
    btns.forEach((b, i) => {
        b.addEventListener('click', () => {
            if (b.disabled) return;
            setSeg(name, i);
            if (onChange) onChange(b.dataset.val, i);
        });
    });
    seg.addEventListener('keydown', (e) => {
        const focused = btns.indexOf(document.activeElement);
        if (focused < 0 || !btns.length) return;
        let next = -1;
        if (e.key === 'ArrowRight' || e.key === 'ArrowDown') next = (focused + 1) % btns.length;
        else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') next = (focused - 1 + btns.length) % btns.length;
        else if (e.key === 'Home') next = 0;
        else if (e.key === 'End') next = btns.length - 1;
        if (next < 0) return;
        e.preventDefault();
        if (btns[next].disabled) return;
        setSeg(name, next);
        btns[next].focus();
        if (onChange) onChange(btns[next].dataset.val, next);
    });
    if (initial >= 0) setSeg(name, initial);
}

function setSeg(name, index) {
    const st = segState[name];
    if (!st || index < 0) return;
    st.btns.forEach((b, i) => {
        const on = i === index;
        b.classList.toggle('is-on', on);
        b.setAttribute('aria-checked', on ? 'true' : 'false');
        b.tabIndex = on ? 0 : -1;
    });
    layoutSeg(name);
}

// The thumb is positioned from the ACTIVE BUTTON'S measured geometry rather
// than a percentage: percentage widths inside the grid container resolved
// against the grid area, which made the pill a quarter of the expected width
// (and hid the active label). Measuring is immune to that and to font/i18n
// width changes.
function layoutSeg(name) {
    const st = segState[name];
    if (!st) return;
    const thumb = $('.seg__thumb', st.seg);
    const idx = st.btns.findIndex((b) => b.classList.contains('is-on'));
    if (!thumb || idx < 0) return;
    const segRect = st.seg.getBoundingClientRect();
    const btnRect = st.btns[idx].getBoundingClientRect();
    if (btnRect.width === 0) return;
    thumb.style.width = btnRect.width + 'px';
    thumb.style.transform = `translateX(${btnRect.left - segRect.left - 3}px)`;
}

function layoutAllSegs() {
    Object.keys(segState).forEach(layoutSeg);
}

function segValue(name) {
    const st = segState[name];
    if (!st) return '';
    const on = st.btns.find((b) => b.classList.contains('is-on'));
    return on ? on.dataset.val : '';
}

// --- city combobox -------------------------------------------------------

let activeCity = -1;
let filteredCities = [];

function cityLabel(c) {
    return lang === 'zh' ? (c.nameZh || c.name) : c.name;
}

function cityCoords(c) {
    const lat = Number(c.lat);
    const lon = Number(c.lon);
    return (Number.isFinite(lat) && Number.isFinite(lon))
        ? `${lat.toFixed(2)}, ${lon.toFixed(2)}`
        : '';
}

function renderCityList(query = '') {
    const list = $('#cityList');
    if (!list) return;
    const q = String(query || '').trim().toLowerCase();
    filteredCities = (cities || []).filter((c) =>
        !q ||
        c.name.toLowerCase().includes(q) ||
        (c.nameZh || '').includes(q) ||
        `${c.lat}`.includes(q) ||
        `${c.lon}`.includes(q)
    );
    const frag = document.createDocumentFragment();
    if (filteredCities.length) {
        filteredCities.forEach((c, i) => {
            const opt = document.createElement('div');
            opt.className = 'combo__opt';
            opt.id = `cityOpt-${i}`;
            opt.setAttribute('role', 'option');
            opt.setAttribute('aria-selected', 'false');
            opt.dataset.i = String(i);
            const left = document.createElement('span');
            left.append(document.createTextNode(cityLabel(c)));
            const other = lang === 'zh' ? (c.name || '') : (c.nameZh || '');
            if (other) {
                const sub = document.createElement('span');
                sub.className = 'sub';
                sub.textContent = other;
                left.append(sub);
            }
            const coords = document.createElement('span');
            coords.className = 'sub';
            coords.textContent = cityCoords(c);
            opt.append(left, coords);
            frag.append(opt);
        });
    } else {
        const empty = document.createElement('div');
        empty.className = 'combo__empty';
        empty.textContent = t('noCity');
        frag.append(empty);
    }
    list.replaceChildren(frag);
    activeCity = filteredCities.length ? 0 : -1;
    highlightCity();
}

function highlightCity() {
    const list = $('#cityList');
    if (!list) return;
    $$('.combo__opt', list).forEach((n, i) => {
        const active = i === activeCity;
        n.classList.toggle('is-active', active);
        n.setAttribute('aria-selected', active ? 'true' : 'false');
    });
    const on = $('.combo__opt.is-active', list);
    const input = $('#cityInput');
    const combo = $('#cityCombo');
    const isOpen = !!(combo && combo.classList.contains('is-open'));
    if (isOpen && activeCity >= 0 && on) {
        if (input) input.setAttribute('aria-activedescendant', `cityOpt-${activeCity}`);
        on.scrollIntoView({ block: 'nearest' });
    } else if (input) {
        input.removeAttribute('aria-activedescendant');
    }
}

function openCombo(open) {
    const combo = $('#cityCombo');
    const input = $('#cityInput');
    if (!combo) return;
    if (open) {
        const r = input.getBoundingClientRect();
        const h = $('#cityList').scrollHeight || 160;
        combo.classList.toggle('is-up', r.bottom + h + 14 > window.innerHeight);
    }
    combo.classList.toggle('is-open', open);
    if (input) {
        input.setAttribute('aria-expanded', open ? 'true' : 'false');
        if (open && activeCity >= 0) input.setAttribute('aria-activedescendant', `cityOpt-${activeCity}`);
        else input.removeAttribute('aria-activedescendant');
    }
}

function pickCity(i) {
    if (i < 0 || i >= filteredCities.length) return;
    const c = filteredCities[i];
    const picked = $('#cityPicked');
    picked.dataset.city = c.name;
    picked.textContent = `${cityLabel(c)} · ${c.name}`;
    $('#cityInput').value = cityLabel(c);
    openCombo(false);
    // Commit through the serialized queue; cfg is updated only after success.
    queueSave($('#cityInput'), { fromLocation: true });
}

function renderCityPicked() {
    const picked = $('#cityPicked');
    if (!picked || !cfg) return;
    const c = (cities || []).find((x) => x.name === cfg.city);
    if (c) {
        picked.dataset.city = c.name;
        picked.textContent = `${cityLabel(c)} · ${c.name}`;
        if ($('#cityInput')) $('#cityInput').value = cityLabel(c);
    } else {
        picked.dataset.city = '';
        picked.textContent = t('nothingYet');
    }
}

// --- panes ---------------------------------------------------------------

function showPane(group, val) {
    const prefix = group === 'mode' ? 'mode' : 'loc';
    $$(`[data-pane^="${prefix}-"]`).forEach((p) => {
        p.classList.toggle('is-on', p.dataset.pane === `${prefix}-${val}`);
    });
    if (group === 'mode') document.documentElement.dataset.mode = val;
}

// --- toast / notes -------------------------------------------------------

let toastTimer = 0;

function toast(text, isError = false) {
    const el = $('#toast');
    if (!el) return;
    $('#toastText').textContent = text;
    el.classList.toggle('error', !!isError);
    el.classList.add('is-on');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.classList.remove('is-on'), 1800);
}

function setLocatingNote(text) {
    const note = $('#noteInfo');
    if (!note) return;
    $('#noteInfoText').textContent = text;
    note.classList.add('is-on');
}

function clearLocatingNote() {
    const note = $('#noteInfo');
    if (note) note.classList.remove('is-on');
}

// --- global error banner -------------------------------------------------

function setLocalError(kind, key, e) {
    const raw = typeof e === 'string'
        ? e
        : (e && typeof e.message === 'string' ? e.message : '');
    localError = { kind, key: key || '', text: raw.trim() };
    dismissedErrorSig = null;
    renderErrorBanner();
}

function clearLocalError(kind) {
    if (!localError || localError.kind !== kind) return;
    localError = null;
    if (dismissedErrorSig && dismissedErrorSig.startsWith(`local|${kind}|`)) dismissedErrorSig = null;
    renderErrorBanner();
}

function activeError() {
    if (localError) {
        const text = localError.text || (localError.key ? t(localError.key) : '');
        if (text) return { text, signature: `local|${localError.kind}|${text}` };
    }
    const backend = status && status.lastError ? String(status.lastError).trim() : '';
    if (backend) return { text: backend, signature: `backend|${backend}` };
    return null;
}

function renderErrorBanner() {
    const backend = status && status.lastError ? String(status.lastError).trim() : '';
    if (backend !== lastBackendError) {
        if (!backend && dismissedErrorSig && dismissedErrorSig.startsWith('backend|')) {
            dismissedErrorSig = null;
        }
        lastBackendError = backend;
    }
    const el = $('#noteError');
    if (!el) return;
    const active = activeError();
    if (!active || dismissedErrorSig === active.signature) {
        el.classList.remove('is-on');
        return;
    }
    const textEl = $('#noteErrorText');
    if (textEl) textEl.textContent = active.text;
    el.classList.add('is-on');
}

function dismissError() {
    const active = activeError();
    if (active) dismissedErrorSig = active.signature;
    renderErrorBanner();
}

// --- state ---------------------------------------------------------------

function applyState(s) {
    if (!s) return;
    status = s;
    renderStatus();
    if (s.update) {
        updateEventEpoch++;
        updateInfo = s.update;
        renderUpdate(s.update);
    }
}

function onStateEvent(s) {
    stateEventEpoch++;
    applyState(s);
}

async function refreshState() {
    const req = ++stateReqSeq;
    const epoch = stateEventEpoch;
    try {
        const s = await GetState();
        // Accept only the newest snapshot and only if no state push arrived
        // while it was in flight. Older responses must not roll the UI back.
        if (req !== stateReqSeq || epoch !== stateEventEpoch) return;
        applyState(s);
    } catch (e) {
        console.error('GetState failed', e);
    }
}

async function reloadFromBackend() {
    try {
        const c = await GetConfig();
        if (c) cfg = c;
    } catch (e) {
        console.error('GetConfig failed', e);
    }
    renderForm();
    await refreshState();
}

async function refreshUpdateInfo() {
    const req = ++updateReqSeq;
    const epoch = updateEventEpoch;
    try {
        const info = await GetUpdateInfo();
        if (req !== updateReqSeq || epoch !== updateEventEpoch) return;
        updateInfo = info;
        renderUpdate(info);
    } catch (e) {
        console.error('GetUpdateInfo failed', e);
    }
}

// renderUpdate paints the updater row: status text, action button label and
// the download progress bar (fed by the update:changed events).
function renderUpdate(info) {
    if (!info) return;
    updateInfo = info;
    // A successful install hand-off keeps the local busy lock until exit.
    // If the backend reports a terminal error instead, release it so the
    // control is usable again.
    if (updateBusy === 'install' && info.state === 'error') updateBusy = '';
    const line = $('#updateStatus');
    const btn = $('#btnUpdate');
    const bar = $('#updateProgress');
    const fill = $('#updateProgressFill');
    if (!line || !btn) return;

    const ver = info.latest ? ' v' + info.latest : '';
    let label = t('checkUpdates');
    let disabled = false;
    let showBar = false;
    let pct = 0;

    switch (info.state) {
        case 'checking':
            line.textContent = t('checkUpdates') + '…';
            disabled = true;
            break;
        case 'available':
            line.textContent = `${t('updateAvailable')}${ver}`;
            label = t('downloadInstall');
            break;
        case 'downloading':
            pct = Math.max(0, Math.min(100, info.progress || 0));
            line.textContent = `${t('downloading')} ${pct}%`;
            label = t('downloading') + '…';
            disabled = true;
            showBar = true;
            break;
        case 'ready':
            line.textContent = `${t('updateReady')}${ver}`;
            label = t('installRestart');
            break;
        case 'installing':
            line.textContent = t('installing');
            disabled = true;
            break;
        case 'uptodate':
            line.textContent = `${t('updateLatest')} v${info.current || ''}`.trim();
            break;
        case 'error':
            line.textContent = info.error || t('updateFailed');
            break;
        default:
            line.textContent = '—';
    }

    if (updateActionError) {
        line.textContent = updateActionError.text || t(updateActionError.key || 'updateActionFailed');
    }
    if (updateBusy === 'check') {
        label = t('checkUpdates') + '…';
        disabled = true;
    } else if (updateBusy === 'download') {
        label = t('downloading') + '…';
        disabled = true;
    } else if (updateBusy === 'install') {
        label = t('installing');
        disabled = true;
    }

    btn.textContent = label;
    btn.disabled = disabled;
    btn.setAttribute('aria-busy', updateBusy ? 'true' : 'false');
    if (bar && fill) {
        bar.hidden = !showBar;
        fill.style.width = pct + '%';
        const rounded = Math.round(pct);
        bar.setAttribute('aria-valuenow', String(rounded));
        bar.setAttribute('aria-valuetext', `${rounded}%`);
    }
}

// --- window controls -----------------------------------------------------

async function updateMaxIcon() {
    try {
        const max = await WindowIsMaximised();
        const btn = $('#btnMax');
        if (!btn) return;
        btn.dataset.i18nAria = max ? 'winRestore' : 'winMax';
        btn.dataset.i18nTitle = max ? 'winRestore' : 'winMax';
        btn.setAttribute('aria-label', max ? t('winRestore') : t('winMax'));
        btn.setAttribute('title', max ? t('winRestore') : t('winMax'));
        btn.innerHTML = max
            ? `<svg viewBox="0 0 10 10" aria-hidden="true"><rect x="1.6" y="3.4" width="5" height="5" rx=".6"/><path d="M3.4 3.4V1.6h5v5H6.6"/></svg>`
            : `<svg viewBox="0 0 10 10" aria-hidden="true"><rect x="2.2" y="2.2" width="5.6" height="5.6" rx=".6"/></svg>`;
    } catch (e) { /* ignore */ }
}

// --- template ------------------------------------------------------------

function template() {
    return `
    <div class="scene" aria-hidden="true"><i class="orb o1"></i><i class="orb o2"></i><i class="orb o3"></i></div>

    <div class="window">
      <header class="titlebar">
        <div class="tb-drag" id="tbDrag">
          <svg class="tb-icon" viewBox="0 0 32 32" aria-hidden="true">
            <defs>
              <linearGradient id="tbG" x1="0" y1="0" x2="1" y2="1">
                <stop offset="0" stop-color="#cfe4ff"/><stop offset=".45" stop-color="#7aa7ff"/>
                <stop offset="1" stop-color="#2f3f86"/>
              </linearGradient>
              <radialGradient id="tbS"><stop offset="0" stop-color="#FFE29A"/><stop offset="1" stop-color="#FFB340"/></radialGradient>
            </defs>
            <rect width="32" height="32" rx="9" fill="url(#tbG)"/>
            <circle cx="21" cy="11" r="4.2" fill="url(#tbS)"/>
            <path d="M13.6 9.2a7.2 7.2 0 1 0 8.6 9.1 5.8 5.8 0 0 1-8.6-9.1z" fill="#F3F6FF" opacity=".95"/>
            <rect x=".5" y=".5" width="31" height="31" rx="8.5" fill="none" stroke="#fff" stroke-opacity=".45"/>
          </svg>
          <span class="tb-title">Auto Dark Mode</span>
        </div>
        <div class="tb-btns">
          <button type="button" class="tb-btn" id="btnMin" data-i18n-aria="winMin" data-i18n-title="winMin" aria-label="Minimize" title="Minimize"><svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2 5h6"/></svg></button>
          <button type="button" class="tb-btn" id="btnMax" data-i18n-aria="winMax" data-i18n-title="winMax" aria-label="Maximize" title="Maximize"><svg viewBox="0 0 10 10" aria-hidden="true"><rect x="2.2" y="2.2" width="5.6" height="5.6" rx=".6"/></svg></button>
          <button type="button" class="tb-btn close" id="btnClose" data-i18n-aria="winClose" data-i18n-title="winClose" aria-label="Close" title="Close"><svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2.4 2.4l5.2 5.2M7.6 2.4L2.4 7.6"/></svg></button>
        </div>
      </header>

      <div class="content" id="content">
        <div class="stack">
        <div class="ambient" aria-hidden="true"></div>

        <section class="glass hero">
          <div>
            <div class="hero-top">
              <span class="badge" id="themeBadge"><i class="dot"></i><span id="themeBadgeText">—</span></span>
              <div class="hero-toggle">
                <label for="enabled" data-i18n="autoSwitch">Auto switching</label>
                <span class="switch"><input type="checkbox" id="enabled"><span class="track"></span><span class="knob"></span></span>
              </div>
            </div>
            <div class="hero-line"><span class="k" id="cdLabel"></span><span class="big" id="cdValue">—</span></div>
            <div class="chips" id="heroChips"></div>
          </div>

          <div class="arc-wrap" id="arcWrap">
            <svg class="arc" viewBox="0 0 360 132" role="img" aria-label="Sun path chart" data-i18n-aria="sunArc">
              <defs>
                <linearGradient id="arcGrad" x1="0" y1="0" x2="1" y2="0">
                  <stop offset="0" stop-color="#FFB340"/><stop offset=".5" stop-color="#FFD166"/>
                  <stop offset="1" stop-color="#FF8A5C"/>
                </linearGradient>
                <linearGradient id="arcGradNight" x1="0" y1="0" x2="1" y2="0">
                  <stop offset="0" stop-color="#7C8BC7"/><stop offset=".5" stop-color="#B9C6F5"/>
                  <stop offset="1" stop-color="#6E7FB8"/>
                </linearGradient>
                <radialGradient id="haloGrad">
                  <stop offset="0" stop-color="#FFD166" stop-opacity=".55"/>
                  <stop offset="1" stop-color="#FFD166" stop-opacity="0"/>
                </radialGradient>
                <radialGradient id="haloNight">
                  <stop offset="0" stop-color="#C9D6FF" stop-opacity=".55"/>
                  <stop offset=".45" stop-color="#9FB2F0" stop-opacity=".22"/>
                  <stop offset="1" stop-color="#8FA3E8" stop-opacity="0"/>
                </radialGradient>
                <linearGradient id="moonGrad" x1="0" y1="0" x2="1" y2="1">
                  <stop offset="0" stop-color="#FFFFFF"/>
                  <stop offset=".55" stop-color="#EDF2FF"/>
                  <stop offset="1" stop-color="#C6D3F2"/>
                </linearGradient>
                <mask id="moonMask" maskUnits="userSpaceOnUse" x="-12" y="-12" width="24" height="24">
                  <circle cx="0" cy="0" r="8" fill="#fff"/>
                  <circle cx="4.3" cy="-2.4" r="6.9" fill="#000"/>
                </mask>
              </defs>
              <path class="track" d="M18 112 H342"/>
              <path class="track" d="M18 112 A 162 96 0 0 1 342 112"/>
              <path class="prog" id="arcProg" d="M18 112 A 162 96 0 0 1 342 112" stroke-dasharray="1000" stroke-dashoffset="1000"/>
              <circle class="halo" id="arcHalo" cx="18" cy="112" r="22"/>
              <circle class="sun" id="arcSun" cx="18" cy="112" r="5.5" fill="#FFD166"/>
              <g id="arcMoonG" class="moon" style="display:none">
                <circle cx="0" cy="0" r="30" fill="url(#haloNight)"/>
                <circle cx="0" cy="0" r="8" fill="url(#moonGrad)" mask="url(#moonMask)"/>
              </g>
            </svg>
            <div class="arc-label">
              <span><span id="arcLeftLabel">Sunrise</span> <b id="arcLeftTime">--:--</b></span>
              <span><span id="arcRightLabel">Sunset</span> <b id="arcRightTime">--:--</b></span>
            </div>
          </div>

          <div class="timeline" id="timeline">
            <div class="bar" id="tlBar"></div>
            <div class="now" id="tlNow" style="left:39%"></div>
            <div class="ticks"><span class="tick">00:00</span><span class="tick">08:00</span><span class="tick">16:00</span><span class="tick">24:00</span></div>
          </div>
        </section>

        <div class="note error global-error" id="noteError" role="alert" aria-atomic="true">
          <span aria-hidden="true">⚠</span>
          <span id="noteErrorText"></span>
          <button type="button" class="note__close" id="noteErrorClose" aria-label="Dismiss error" title="Dismiss error" data-i18n-aria="dismissError" data-i18n-title="dismissError"><span aria-hidden="true">×</span></button>
        </div>

        <div class="cols">
          <section class="glass card">
            <div class="card-head">
              <span class="ico"><svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 1.8"/></svg></span>
              <h2 id="scheduleTitle" data-i18n="schedule">Schedule</h2>
              <span class="hint autosave-hint" data-i18n="autoSave">Auto-saved</span>
            </div>
            <div class="seg" data-seg="mode" role="radiogroup" aria-labelledby="scheduleTitle" style="--n:2;--i:0">
              <span class="seg__thumb"></span>
              <button type="button" class="seg__btn is-on" role="radio" aria-checked="true" data-val="solar"><span data-i18n="modeSolarShort">Sunrise / sunset</span></button>
              <button type="button" class="seg__btn" role="radio" aria-checked="false" data-val="fixed"><span data-i18n="modeFixedShort">Fixed times</span></button>
            </div>

            <div class="pane is-on" data-pane="mode-solar" style="margin-top:12px">
              <div class="field"><span class="lab" data-i18n="sunriseToLight">Sunrise → light</span><span class="val" id="schRise">--:--</span></div>
              <div class="field"><span class="lab" data-i18n="sunsetToDark">Sunset → dark</span><span class="val" id="schSet">--:--</span></div>
              <div class="field"><span class="lab" data-i18n="todayDaylight">Daylight today</span><span class="val"><span class="muted" id="daylight">—</span></span></div>
              <div class="field"><span class="lab" data-i18n="currentPeriod">Current period</span><span class="val" id="curPeriod">—</span></div>
            </div>

            <div class="pane" data-pane="mode-fixed" style="margin-top:12px">
              <div class="field"><label class="lab" for="darkStart" data-i18n="labelDarkFrom">Dark from</label><span class="val"><input type="time" id="darkStart"></span></div>
              <div class="field"><label class="lab" for="lightStart" data-i18n="labelLightFrom">Light from</label><span class="val"><input type="time" id="lightStart"></span></div>
              <div class="field"><span class="lab" data-i18n="darkDuration">Dark hours</span><span class="val"><span class="muted" id="fixedDarkDur">—</span></span></div>
              <div class="field"><span class="lab" data-i18n="lightDuration">Light hours</span><span class="val"><span class="muted" id="fixedLightDur">—</span></span></div>
            </div>
          </section>

          <section class="glass card">
            <div class="card-head">
              <span class="ico"><svg viewBox="0 0 24 24"><path d="M12 21s6.5-5.6 6.5-10.5a6.5 6.5 0 1 0-13 0C5.5 15.4 12 21 12 21z"/><circle cx="12" cy="10.5" r="2.4"/></svg></span>
              <h2 id="locationTitle" data-i18n="location">Location</h2>
              <span class="hint" id="locHint" aria-live="polite"></span>
            </div>
            <div class="seg" data-seg="loc" role="radiogroup" aria-labelledby="locationTitle" style="--n:3;--i:0">
              <span class="seg__thumb"></span>
              <button type="button" class="seg__btn is-on" role="radio" aria-checked="true" data-val="auto"><span data-i18n="locAutoShort">Auto</span></button>
              <button type="button" class="seg__btn" role="radio" aria-checked="false" data-val="manual"><span data-i18n="locManualShort">Manual</span></button>
              <button type="button" class="seg__btn" role="radio" aria-checked="false" data-val="city"><span data-i18n="locCityShort">City</span></button>
            </div>
            <div class="inline-error" id="locDraftNote" role="status" hidden></div>

            <div class="pane is-on" data-pane="loc-auto" style="margin-top:12px">
              <div class="field"><span class="lab" data-i18n="locSource">Source</span><span class="val" id="locSourceVal">—</span></div>
              <div class="field"><span class="lab" data-i18n="statusCoords">Coordinates</span><span class="val" id="locCoordsVal">—</span></div>
              <div class="field" style="justify-content:flex-start">
                <button type="button" class="btn" id="detectBtn">
                  <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
                    <path d="M20 12a8 8 0 1 1-2.3-5.6"/><path d="M20 4v4h-4"/>
                  </svg>
                  <span id="detectBtnText" data-i18n="detectNow">Detect now</span>
                </button>
              </div>
              <div class="note info" id="noteInfo"><span class="spinner"></span><span id="noteInfoText"></span></div>
            </div>

            <div class="pane" data-pane="loc-manual" style="margin-top:12px">
              <div class="field"><label class="lab" for="lat" data-i18n="latitude">Latitude</label><span class="val"><input type="number" step="0.0001" min="-90" max="90" inputmode="decimal" id="lat" placeholder="0" aria-describedby="locDraftNote"></span></div>
              <div class="field"><label class="lab" for="lon" data-i18n="longitude">Longitude</label><span class="val"><input type="number" step="0.0001" min="-180" max="180" inputmode="decimal" id="lon" placeholder="0" aria-describedby="locDraftNote"></span></div>
            </div>

            <div class="pane" data-pane="loc-city" style="margin-top:12px">
              <div class="combo" id="cityCombo">
                <input class="combo__input" id="cityInput" type="text" autocomplete="off"
                       role="combobox" aria-expanded="false" aria-controls="cityList"
                       aria-autocomplete="list" aria-label="Search city" aria-describedby="locDraftNote"
                       data-i18n-aria="searchCity" data-i18n-placeholder="searchCity" placeholder="Search city…">
                <div class="combo__list" id="cityList" role="listbox"></div>
              </div>
              <div class="field" style="margin-top:8px">
                <span class="lab" data-i18n="selectedCity">Selected</span>
                <span class="val" id="cityPicked">—</span>
              </div>
            </div>
          </section>
        </div>

        <section class="glass card">
            <div class="card-head">
              <span class="ico"><svg viewBox="0 0 24 24"><path d="M4 7h10M18 7h2M4 17h4M12 17h8"/><circle cx="16" cy="7" r="2.2"/><circle cx="10" cy="17" r="2.2"/></svg></span>
              <h2 data-i18n="general">General</h2>
              <span class="hint autosave-hint" data-i18n="autoSave">Auto-saved</span>
            </div>

            <div class="field" style="border-top:0;padding-top:0">
              <span class="lab" id="themeLabel" data-i18n="themeOverride">Theme override</span>
              <span class="val val--stack">
                <span class="seg" data-seg="theme" role="radiogroup" aria-labelledby="themeLabel" aria-describedby="themeOverrideHint" style="--n:3;--i:0;min-width:246px">
                  <span class="seg__thumb"></span>
                  <button type="button" class="seg__btn is-on" role="radio" aria-checked="true" data-val="auto"><span data-i18n="themeAuto">Follow schedule</span></button>
                  <button type="button" class="seg__btn" role="radio" aria-checked="false" data-val="dark"><span data-i18n="themeDark">Dark</span></button>
                  <button type="button" class="seg__btn" role="radio" aria-checked="false" data-val="light"><span data-i18n="themeLight">Light</span></button>
                </span>
                <small class="field-hint" id="themeOverrideHint" data-i18n="themeOverrideHint">Stays active until you choose Follow schedule.</small>
              </span>
            </div>

            <div class="field">
              <label class="lab" for="lang" data-i18n="language">Language</label>
              <span class="val">
                <div class="select-wrap">
                  <select class="select-native" id="lang">
                    <option value="" data-i18n="followSystem">Follow system</option>
                    <option value="en">English</option>
                    <option value="zh">中文</option>
                  </select>
                  <svg class="select-chevron" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 9l6 6 6-6"/></svg>
                </div>
              </span>
            </div>

            <div class="field">
              <label class="lab" for="autoStart" data-i18n="launchAtLogin">Launch at login</label>
              <span class="val"><span class="switch"><input type="checkbox" id="autoStart"><span class="track"></span><span class="knob"></span></span></span>
            </div>

            <div class="field">
              <label class="lab" for="closeTray" data-i18n="closeToTray">Minimize to tray on close</label>
              <span class="val"><span class="switch"><input type="checkbox" id="closeTray"><span class="track"></span><span class="knob"></span></span></span>
            </div>

            <div class="field">
              <label class="lab" for="autoUpdateCheck" data-i18n="autoUpdateCheck">Check for updates automatically</label>
              <span class="val"><span class="switch"><input type="checkbox" id="autoUpdateCheck"><span class="track"></span><span class="knob"></span></span></span>
          </div>
        </section>

        <section class="glass card">
          <div class="card-head">
            <span class="ico"><svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="8.5"/><path d="M12 11v5.5M12 7.8v.4"/></svg></span>
            <h2 data-i18n="about">About</h2>
          </div>
          <div class="about-row">
            <span class="k" data-i18n="version">Version</span>
            <span class="v" id="aboutVersion">—</span>
          </div>
          <div class="about-row">
            <span class="k" data-i18n="updateTitle">Updates</span>
            <span class="about-links">
              <span class="muted" id="updateStatus" aria-live="polite" aria-atomic="true">—</span>
              <button type="button" class="btn small" id="btnUpdate" data-i18n="checkUpdates">Check for updates</button>
            </span>
          </div>
          <div class="update-progress" id="updateProgress" role="progressbar" aria-label="Update progress" aria-valuemin="0" aria-valuemax="100" aria-valuenow="0" data-i18n-aria="updateProgress" hidden><i id="updateProgressFill"></i></div>
          <div class="about-row">
            <span class="k" data-i18n="repoLinks">Repository &amp; updates</span>
            <span class="about-links">
              <button class="btn small" id="btnRepo" data-i18n="openRepo">GitHub repository</button>
              <button class="btn small" id="btnReleases" data-i18n="openReleases">Release page</button>
              <button class="btn small" id="btnLogs" data-i18n="openLogs">Open log folder</button>
            </span>
          </div>
          <div class="about-row">
            <span class="k" data-i18n="diagnostics">Diagnostic log</span>
            <span class="v about-path">%APPDATA%\\AutoDarkMode\\app.log</span>
          </div>
        </section>

        <footer class="foot" id="appVersion"></footer>
        </div>
      </div>
    </div>

    <div class="toast" id="toast" role="status" aria-live="polite">
      <svg viewBox="0 0 24 24"><path d="M4 12.5l5 5L20 6.5"/></svg>
      <span id="toastText">Saved</span>
    </div>`;
}

// --- boot ----------------------------------------------------------------

async function applySettingCall(control, task, onSuccess) {
    setBusy(control, true);
    let ok = false;
    try {
        await enqueueCommit(task);
        ok = true;
        if (onSuccess) onSuccess();
        clearLocalError('setting');
        toast(t('saved'));
    } catch (e) {
        console.error('setting update failed', e);
        setLocalError('setting', 'saveFailed', e);
        await reloadFromBackend();
    } finally {
        setBusy(control, false);
        if (ok) await refreshState();
        renderErrorBanner();
    }
}

async function init() {
    const root = $('#app');
    // Establish the language before the first paint. GetLang is authoritative;
    // navigator is only the fallback if that binding fails.
    let initialLang = systemLang();
    try {
        const effectiveLang = await GetLang();
        if (I18N[effectiveLang]) initialLang = effectiveLang;
    } catch (e) {
        console.error('GetLang failed', e);
    }
    root.innerHTML = template();
    updateMaxIcon();
    applyLanguage(initialLang);

    // Version (footer + about)
    try {
        const v = await GetVersion();
        if (v) {
            $('#appVersion').textContent = 'v' + v;
            $('#aboutVersion').textContent = 'v' + v;
        }
    } catch (e) {
        console.error('GetVersion failed', e);
    }

    try {
        cities = (await GetCities()) || [];
    } catch (e) {
        cities = [];
    }

    try {
        cfg = await GetConfig();
    } catch (e) {
        console.error('GetConfig failed', e);
    }

    // Segments
    setupSeg('mode', (v) => {
        showPane('mode', v);
        queueSave(segState.mode.btns);
    });
    setupSeg('loc', (v) => {
        showPane('loc', v);
        const draft = updateLocDraftNote();
        if (!draft.valid) return;
        queueSave(segState.loc.btns, { fromLocation: true });
    });
    setupSeg('theme', (v) => {
        applySettingCall(segState.theme.btns, () => SetManualTheme(v), () => {
            if (cfg) cfg.manualTheme = v;
        });
    });

    renderForm();
    applyLanguage((cfg && cfg.lang) || initialLang);
    renderCityList('');
    openCombo(false);
    requestAnimationFrame(layoutAllSegs);

    // Live state pushed from the backend (scheduler / apply / language).
    EventsOn('state', onStateEvent);
    await refreshState();

    // --- controls ---------------------------------------------------------
    const bindCheck = (sel, setter, key) => {
        const el = $(sel);
        if (!el) return;
        el.addEventListener('change', () => {
            const value = el.checked;
            applySettingCall(el, () => setter(value), () => {
                if (cfg) cfg[key] = value;
            });
        });
    };
    bindCheck('#enabled', SetEnabled, 'enabled');
    bindCheck('#autoStart', SetAutoStart, 'autoStart');
    bindCheck('#closeTray', SetCloseTray, 'closeToTray');

    const langSelect = $('#lang');
    if (langSelect) {
        langSelect.addEventListener('change', () => {
            const value = langSelect.value;
            applySettingCall(langSelect, () => SetLang(value), () => {
                if (cfg) cfg.lang = value;
            });
        });
    }

    if ($('#autoUpdateCheck')) {
        $('#autoUpdateCheck').addEventListener('change', (e) => {
            queueSave(e.currentTarget);
        });
    }
    ['#darkStart', '#lightStart'].forEach((sel) => {
        $(sel).addEventListener('change', (e) => queueSave(e.currentTarget));
    });
    ['#lat', '#lon'].forEach((sel) => {
        const el = $(sel);
        el.addEventListener('input', updateLocDraftNote);
        el.addEventListener('change', () => {
            updateLocDraftNote();
            queueSave(el, { fromLocation: true });
        });
    });

    // City combobox
    const cityInput = $('#cityInput');
    cityInput.addEventListener('focus', () => { renderCityList(cityInput.value); openCombo(true); });
    cityInput.addEventListener('input', () => { renderCityList(cityInput.value); openCombo(true); });
    cityInput.addEventListener('blur', () => {
        requestAnimationFrame(() => {
            const combo = $('#cityCombo');
            if (!combo || !combo.contains(document.activeElement)) openCombo(false);
        });
    });
    cityInput.addEventListener('keydown', (e) => {
        if (e.key === 'ArrowDown') { e.preventDefault(); activeCity = Math.min(activeCity + 1, filteredCities.length - 1); highlightCity(); }
        if (e.key === 'ArrowUp') { e.preventDefault(); activeCity = Math.max(activeCity - 1, 0); highlightCity(); }
        if (e.key === 'Enter') { e.preventDefault(); pickCity(activeCity); }
        if (e.key === 'Escape') { openCombo(false); cityInput.blur(); }
    });
    $('#cityList').addEventListener('mousedown', (e) => {
        const opt = e.target.closest('.combo__opt');
        if (opt) { e.preventDefault(); pickCity(Number(opt.dataset.i)); }
    });
    document.addEventListener('mousedown', (e) => {
        if (!e.target.closest('#cityCombo')) openCombo(false);
    });
    $('#noteErrorClose').addEventListener('click', dismissError);

    // Detect button
    $('#detectBtn').addEventListener('click', async () => {
        const btn = $('#detectBtn');
        const label = $('#detectBtnText');
        if (detecting) return;
        setBusy(btn, true);
        label.textContent = t('detecting');
        detecting = true;
        clearLocalError('detect');
        clearLocatingNote();
        try {
            const r = await DetectLocation();
            if (r && r.error) {
                setLocalError('detect', 'detectFailed', r.error);
            } else {
                clearLocalError('detect');
                toast(t('saved'));
            }
        } catch (e) {
            console.error('DetectLocation failed', e);
            setLocalError('detect', 'detectFailed', e);
        } finally {
            detecting = false;
            clearLocatingNote();
            setBusy(btn, false);
            label.textContent = t('detectNow');
            renderErrorBanner();
            await refreshState();
        }
    });

    // Location progress events
    EventsOn('locating', (p) => {
        if (!detecting || !p || !p.stage) return;
        const key = 'locating' + cap(p.stage);
        setLocatingNote((key in I18N[lang]) ? t(key) : t('locatingPermission'));
    });

    // About
    $('#btnRepo').addEventListener('click', () => OpenRepository());
    $('#btnReleases').addEventListener('click', () => OpenReleases());
    $('#btnLogs').addEventListener('click', () => OpenLogsFolder());

    // --- updater ----------------------------------------------------------
    $('#btnUpdate').addEventListener('click', async () => {
        if (updateBusy) return;
        const state = updateInfo ? updateInfo.state : 'idle';
        updateActionError = null;
        if (state === 'available') {
            updateBusy = 'download';
            renderUpdate(updateInfo);
            try {
                await DownloadUpdate();
            } catch (e) {
                console.error('DownloadUpdate failed', e);
                updateActionError = { key: 'updateActionFailed', text: rawError(e) };
            } finally {
                updateBusy = '';
                await refreshUpdateInfo();
                renderUpdate(updateInfo);
            }
        } else if (state === 'ready') {
            updateBusy = 'install';
            renderUpdate(updateInfo);
            let started = false;
            try {
                await InstallUpdate();
                started = true;
            } catch (e) {
                console.error('InstallUpdate failed', e);
                updateActionError = { key: 'updateActionFailed', text: rawError(e) };
            } finally {
                if (started) {
                    // Keep the button disabled until the event or process exit:
                    // there is no safe second "install" click while handing off
                    // to the installer helper.
                    updateInfo = Object.assign({}, updateInfo || {}, { state: 'installing' });
                    renderUpdate(updateInfo);
                } else {
                    updateBusy = '';
                    await refreshUpdateInfo();
                    renderUpdate(updateInfo);
                }
            }
        } else {
            updateBusy = 'check';
            renderUpdate(updateInfo);
            try {
                const info = await CheckForUpdate();
                updateEventEpoch++;
                updateInfo = info;
                renderUpdate(info);
            } catch (e) {
                console.error('CheckForUpdate failed', e);
                updateActionError = { key: 'updateActionFailed', text: rawError(e) };
                await refreshUpdateInfo();
            } finally {
                updateBusy = '';
                renderUpdate(updateInfo);
            }
        }
    });
    EventsOn('update:changed', (info) => {
        updateEventEpoch++;
        updateInfo = info;
        renderUpdate(info);
    });

    // --- window controls --------------------------------------------------
    $('#btnMin').addEventListener('click', () => WindowMinimise());
    $('#btnMax').addEventListener('click', () => { WindowToggleMaximise(); setTimeout(updateMaxIcon, 150); });
    $('#btnClose').addEventListener('click', async () => {
        const btn = $('#btnClose');
        btn.disabled = true;
        try {
            // Every UI change is already in this serialized chain (change fires
            // before click when focus leaves an edited field); wait for it to
            // land before the webview may be destroyed.
            for (;;) {
                const chain = commitChain;
                await chain;
                if (chain === commitChain) break;
            }
        } catch (e) {
            console.error('flush before close failed', e);
        }
        if (cfg && cfg.closeToTray) WindowHide();
        else Quit();
        btn.disabled = false;
    });
    $('#tbDrag').addEventListener('dblclick', () => { WindowToggleMaximise(); setTimeout(updateMaxIcon, 150); });
    window.addEventListener('resize', updateMaxIcon);
    window.addEventListener('resize', layoutAllSegs);
    updateMaxIcon();

    // Keep the countdown honest without waiting for a state push.
    setInterval(() => { if (status) renderHero(); }, 30000);

    // Inter is a webfont: re-measure the pills once it has actually loaded.
    if (document.fonts && document.fonts.ready) {
        document.fonts.ready.then(layoutAllSegs);
    }
}

init();
