export namespace config {
	
	export class Config {
	    udp_port: number;
	    management_port: number;
	    federation: string;
	    auto_ip_range: string;
	    spoof_protection: boolean;
	    auto_start_svc: boolean;
	    auto_restart: boolean;
	    close_action: string;
	    theme: string;
	    log_level: string;
	    record_raw_log: boolean;
	    verbose: boolean;
	    log_max_size_mb: number;
	    log_max_backups: number;
	    log_ui_buffer: number;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.udp_port = source["udp_port"];
	        this.management_port = source["management_port"];
	        this.federation = source["federation"];
	        this.auto_ip_range = source["auto_ip_range"];
	        this.spoof_protection = source["spoof_protection"];
	        this.auto_start_svc = source["auto_start_svc"];
	        this.auto_restart = source["auto_restart"];
	        this.close_action = source["close_action"];
	        this.theme = source["theme"];
	        this.log_level = source["log_level"];
	        this.record_raw_log = source["record_raw_log"];
	        this.verbose = source["verbose"];
	        this.log_max_size_mb = source["log_max_size_mb"];
	        this.log_max_backups = source["log_max_backups"];
	        this.log_ui_buffer = source["log_ui_buffer"];
	    }
	}

}

export namespace logger {
	
	export class Entry {
	    id: number;
	    time: string;
	    level: string;
	    source: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.time = source["time"];
	        this.level = source["level"];
	        this.source = source["source"];
	        this.message = source["message"];
	    }
	}

}

export namespace main {
	
	export class AppInfo {
	    name: string;
	    version: string;
	    author: string;
	    supernode_version: string;
	    base_dir: string;
	
	    static createFrom(source: any = {}) {
	        return new AppInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.version = source["version"];
	        this.author = source["author"];
	        this.supernode_version = source["supernode_version"];
	        this.base_dir = source["base_dir"];
	    }
	}
	export class MetricsSnapshot {
	    nodes: mgmt.Edge[];
	    node_count: number;
	    comm_count: number;
	    fwd_rate: number;
	    reg_rate: number;
	    total_fwd: number;
	    total_reg: number;
	    errors: number;
	    uptime_sec: number;
	    pid: number;
	    state: string;
	    stats: mgmt.PacketStats;
	    log_dropped: number;
	
	    static createFrom(source: any = {}) {
	        return new MetricsSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nodes = this.convertValues(source["nodes"], mgmt.Edge);
	        this.node_count = source["node_count"];
	        this.comm_count = source["comm_count"];
	        this.fwd_rate = source["fwd_rate"];
	        this.reg_rate = source["reg_rate"];
	        this.total_fwd = source["total_fwd"];
	        this.total_reg = source["total_reg"];
	        this.errors = source["errors"];
	        this.uptime_sec = source["uptime_sec"];
	        this.pid = source["pid"];
	        this.state = source["state"];
	        this.stats = this.convertValues(source["stats"], mgmt.PacketStats);
	        this.log_dropped = source["log_dropped"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace manager {
	
	export class EnvCheck {
	    port_ok: boolean;
	    port_detail: string;
	    port_owners: winutil.PortOwner[];
	    orphan_ok: boolean;
	    orphan_detail: string;
	    job_bound: boolean;
	    firewall_ok: boolean;
	    firewall_msg: string;
	    binary_ok: boolean;
	    binary_path: string;
	
	    static createFrom(source: any = {}) {
	        return new EnvCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.port_ok = source["port_ok"];
	        this.port_detail = source["port_detail"];
	        this.port_owners = this.convertValues(source["port_owners"], winutil.PortOwner);
	        this.orphan_ok = source["orphan_ok"];
	        this.orphan_detail = source["orphan_detail"];
	        this.job_bound = source["job_bound"];
	        this.firewall_ok = source["firewall_ok"];
	        this.firewall_msg = source["firewall_msg"];
	        this.binary_ok = source["binary_ok"];
	        this.binary_path = source["binary_path"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Status {
	    state: string;
	    pid: number;
	    started_at: number;
	    uptime_sec: number;
	    udp_port: number;
	    management_port: number;
	    spoof_enabled: boolean;
	    job_bound: boolean;
	    version: string;
	    last_error: string;
	    spoof_hint: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.pid = source["pid"];
	        this.started_at = source["started_at"];
	        this.uptime_sec = source["uptime_sec"];
	        this.udp_port = source["udp_port"];
	        this.management_port = source["management_port"];
	        this.spoof_enabled = source["spoof_enabled"];
	        this.job_bound = source["job_bound"];
	        this.version = source["version"];
	        this.last_error = source["last_error"];
	        this.spoof_hint = source["spoof_hint"];
	    }
	}

}

export namespace mgmt {
	
	export class Edge {
	    community: string;
	    ip4addr: string;
	    purgeable: number;
	    macaddr: string;
	    sockaddr: string;
	    proto: string;
	    desc: string;
	    last_seen: number;
	    last_ago: number;
	
	    static createFrom(source: any = {}) {
	        return new Edge(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.community = source["community"];
	        this.ip4addr = source["ip4addr"];
	        this.purgeable = source["purgeable"];
	        this.macaddr = source["macaddr"];
	        this.sockaddr = source["sockaddr"];
	        this.proto = source["proto"];
	        this.desc = source["desc"];
	        this.last_seen = source["last_seen"];
	        this.last_ago = source["last_ago"];
	    }
	}
	export class PacketStats {
	    forward_pkt: number;
	    broadcast_pkt: number;
	    reg_super_pkt: number;
	    reg_super_nak: number;
	    errors: number;
	
	    static createFrom(source: any = {}) {
	        return new PacketStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.forward_pkt = source["forward_pkt"];
	        this.broadcast_pkt = source["broadcast_pkt"];
	        this.reg_super_pkt = source["reg_super_pkt"];
	        this.reg_super_nak = source["reg_super_nak"];
	        this.errors = source["errors"];
	    }
	}

}

export namespace winutil {
	
	export class PortOwner {
	    pid: number;
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new PortOwner(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pid = source["pid"];
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}

}

