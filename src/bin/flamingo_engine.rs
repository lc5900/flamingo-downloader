//! Private stdio host for the MyGO desktop client.

use std::{
    fs::{self, OpenOptions},
    io::{self, BufRead, Write},
    path::{Path, PathBuf},
    sync::Arc,
};

use anyhow::{Context, Result, bail};
use flamingo_downloader::{
    db::Database,
    download_service::DownloadService,
    events::EventEmitter,
    init_backend,
    models::{AddTaskOptions, GlobalSettings, LinkParseInput, Task, TaskStatus, TaskType},
};
use serde::Deserialize;
use serde_json::{Map, Value, json, to_value};

const BRIDGE_PORT: u16 = 17789;

struct SilentUpdates;

impl EventEmitter for SilentUpdates {
    fn emit_task_update(&self, _: &[Task]) -> Result<()> {
        Ok(())
    }
}

#[derive(Deserialize)]
struct Request {
    id: u64,
    #[serde(flatten)]
    command: Command,
}

#[derive(Deserialize)]
#[serde(tag = "method", content = "data", rename_all = "snake_case")]
enum Command {
    Snapshot,
    Add(Box<AddRequest>),
    Inspect { id: String },
    Change(TaskChange),
    Discover { text: String, scan: bool },
    Suggest { source: String },
    Settings,
    Configure(Map<String, Value>),
    Tool(Tool),
}

#[derive(Deserialize)]
struct AddRequest {
    sources: Vec<String>,
    #[serde(default)]
    options: AddTaskOptions,
}

#[derive(Deserialize)]
struct TaskChange {
    ids: Vec<String>,
    #[serde(flatten)]
    action: TaskAction,
}

#[derive(Deserialize)]
#[serde(tag = "action", rename_all = "snake_case")]
enum TaskAction {
    Pause,
    Resume,
    Retry,
    StopSeeding,
    Move { position: String },
    Remove { delete_files: bool },
    OpenFile,
    OpenDirectory,
    CopyPath,
    Category { category: String },
    SelectFiles { indexes: Vec<usize> },
    RuntimeOptions { options: Value },
}

#[derive(Deserialize)]
#[serde(tag = "action", rename_all = "snake_case")]
enum Tool {
    PauseAll,
    ResumeAll,
    ClearCompleted,
    Runtime { id: String },
    Diagnostics,
    StartupCheck,
    DetectEngine,
    Ping,
    Restart,
    SaveSession,
    DebugBundle,
    Logs,
    ClearLogs,
    Export,
    Import { snapshot: String },
    BridgeStatus,
    RotateToken,
    Reset,
    CheckEngineUpdate,
    UpdateEngine,
    AppUpdate,
}

fn tasks(service: &DownloadService, status: Option<TaskStatus>) -> Result<Vec<Task>> {
    service.list_tasks(status, i32::MAX as u32, 0)
}

fn source_type(source: &str) -> TaskType {
    if source.starts_with("magnet:") {
        TaskType::Magnet
    } else if Path::new(source)
        .extension()
        .is_some_and(|ext| ext.eq_ignore_ascii_case("torrent"))
        && !source.contains("://")
    {
        TaskType::Torrent
    } else {
        TaskType::Http
    }
}

async fn add(service: &DownloadService, source: &str, options: AddTaskOptions) -> Result<String> {
    match source_type(source) {
        TaskType::Magnet => service.add_magnet(source, options).await,
        TaskType::Torrent => service.add_torrent_from_file(source, options).await,
        _ => service.add_url(source, options).await,
    }
}

async fn apply(service: &DownloadService, id: &str, action: &TaskAction) -> Result<Value> {
    match action {
        TaskAction::Pause => service.pause_task(id).await?,
        TaskAction::Resume => service.resume_task(id).await?,
        TaskAction::Retry => service.retry_task(id).await?,
        TaskAction::StopSeeding => service.stop_seeding(id).await?,
        TaskAction::Move { position } => service.move_task_position(id, position).await?,
        TaskAction::Remove { delete_files } => service.remove_task(id, *delete_files).await?,
        TaskAction::OpenFile => service.open_task_file(id).await?,
        TaskAction::OpenDirectory => service.open_task_dir(id).await?,
        TaskAction::CopyPath => return Ok(to_value(service.get_task_primary_path(id)?)?),
        TaskAction::Category { category } => {
            service.set_task_category(id, Some(category.trim()))?
        }
        TaskAction::SelectFiles { indexes } => {
            if indexes.is_empty() {
                bail!("Select at least one file.");
            }
            service.set_task_file_selection(id, indexes).await?;
        }
        TaskAction::RuntimeOptions { options } => {
            service
                .set_task_runtime_options(id, options.clone())
                .await?;
        }
    }
    Ok(Value::Null)
}

fn outcome(key: &str, result: Result<Value>) -> Value {
    match result {
        Ok(value) => json!({ "key": key, "value": value }),
        Err(error) => json!({ "key": key, "error": error.to_string() }),
    }
}

async fn run_tool(service: &DownloadService, tool: Tool) -> Result<Value> {
    let value = match tool {
        Tool::PauseAll => to_value(service.pause_all().await?)?,
        Tool::ResumeAll => to_value(service.resume_all().await?)?,
        Tool::ClearCompleted => {
            let action = TaskAction::Remove {
                delete_files: false,
            };
            let mut results = Vec::new();
            for task in tasks(service, Some(TaskStatus::Completed))? {
                results.push(outcome(&task.id, apply(service, &task.id, &action).await));
            }
            to_value(results)?
        }
        Tool::Runtime { id } => service.get_task_runtime_status(&id).await?,
        Tool::Diagnostics => to_value(service.get_diagnostics().await?)?,
        Tool::StartupCheck => to_value(service.startup_self_check_summary().await?)?,
        Tool::DetectEngine => to_value(service.detect_aria2_bin_paths()?)?,
        Tool::Ping => to_value(service.rpc_ping().await?)?,
        Tool::Restart => to_value(service.restart_aria2().await?)?,
        Tool::SaveSession => to_value(service.save_session().await?)?,
        Tool::DebugBundle => to_value(service.export_debug_bundle().await?)?,
        Tool::Logs => to_value(service.list_operation_logs(500)?)?,
        Tool::ClearLogs => to_value(service.clear_operation_logs()?)?,
        Tool::Export => to_value(service.export_task_list_json()?)?,
        Tool::Import { snapshot } => to_value(service.import_task_list_json(&snapshot)?)?,
        Tool::BridgeStatus => to_value(service.check_browser_bridge_status().await?)?,
        Tool::RotateToken => to_value(service.rotate_browser_bridge_token()?)?,
        Tool::Reset => to_value(
            service
                .reset_global_settings_with_bridge_port(BRIDGE_PORT)
                .await?,
        )?,
        Tool::CheckEngineUpdate => to_value(service.check_aria2_update().await?)?,
        Tool::UpdateEngine => to_value(service.update_aria2_now().await?)?,
        Tool::AppUpdate => to_value(service.get_app_update_strategy()?)?,
    };
    Ok(value)
}

async fn dispatch(service: &DownloadService, command: Command) -> Result<Value> {
    match command {
        Command::Snapshot => Ok(json!({
            "tasks": tasks(service, None)?,
            "storage": service.get_storage_summary().ok(),
            "notice": service.consume_startup_notice()?,
        })),
        Command::Add(input) => {
            let mut results = Vec::new();
            for source in input.sources {
                let source = source.trim();
                results.push(outcome(
                    source,
                    add(service, source, input.options.clone())
                        .await
                        .and_then(|id| Ok(to_value(id)?)),
                ));
            }
            Ok(to_value(results)?)
        }
        Command::Inspect { id } => {
            let (task, files) = service.get_task_detail(&id).await?;
            Ok(json!({ "task": task, "files": files, "merge": service.get_media_merge_job(&id)? }))
        }
        Command::Change(change) => {
            let mut results = Vec::new();
            for id in change.ids {
                results.push(outcome(&id, apply(service, &id, &change.action).await));
            }
            Ok(to_value(results)?)
        }
        Command::Discover { text, scan } => {
            let result = if scan {
                service.scan_page_resources(text.trim()).await?
            } else {
                service.parse_link_candidates(LinkParseInput {
                    text,
                    source_kind: Some("text".into()),
                    ..Default::default()
                })?
            };
            Ok(to_value(result)?)
        }
        Command::Suggest { source } => Ok(to_value(
            service.suggest_save_dir_detail(source_type(&source), Some(&source))?,
        )?),
        Command::Settings => Ok(to_value(service.get_global_settings()?)?),
        Command::Configure(patch) => {
            let mut settings = to_value(service.get_global_settings()?)?;
            let current = settings.as_object_mut().context("settings object")?;
            for (key, value) in patch {
                if !current.contains_key(&key) {
                    bail!("Unknown setting: {key}");
                }
                current.insert(key, value);
            }
            service
                .set_global_settings(serde_json::from_value::<GlobalSettings>(settings)?)
                .await?;
            Ok(to_value(service.get_global_settings()?)?)
        }
        Command::Tool(tool) => run_tool(service, tool).await,
    }
}

#[tokio::main]
async fn main() -> Result<()> {
    let profile = std::env::args_os()
        .nth(1)
        .map(PathBuf::from)
        .context("Usage: flamingo_engine <profile-directory>")?;
    let runtime = profile.join("runtime");
    fs::create_dir_all(&runtime)?;
    let lock = OpenOptions::new()
        .create(true)
        .truncate(false)
        .read(true)
        .write(true)
        .open(runtime.join("engine.lock"))?;
    fs2::FileExt::try_lock_exclusive(&lock).context("This profile is already open.")?;
    stage_aria2(&profile)?;
    let db_path = runtime.join("app.db");
    // Keep the side-by-side native edition from claiming Tauri's default port.
    Database::new(&db_path)?
        .set_setting_if_absent("browser_bridge_port", &BRIDGE_PORT.to_string())?;
    let handles = init_backend(&profile, &db_path, Arc::new(SilentUpdates)).await?;
    let result = serve(&handles.service).await;
    if handles.aria2.endpoint().await.is_some() {
        let _ = handles.service.save_session().await;
    }
    let _ = handles.aria2.stop().await;
    result
}

fn stage_aria2(profile: &Path) -> Result<()> {
    let binary = if cfg!(windows) {
        "aria2c.exe"
    } else {
        "aria2c"
    };
    let directory = profile.join("aria2").join("bin");
    let destination = directory.join(binary);
    if destination.is_file() {
        return Ok(());
    }
    let bundled = std::env::var_os("FLAMINGO_NATIVE_RESOURCES")
        .map(|root| PathBuf::from(root).join("aria2").join("bin").join(binary))
        .into_iter();
    let system = std::env::var_os("PATH")
        .map(|path| {
            std::env::split_paths(&path)
                .map(|dir| dir.join(binary))
                .collect::<Vec<_>>()
        })
        .unwrap_or_default();
    if let Some(source) = bundled.chain(system).find(|path| path.is_file()) {
        fs::create_dir_all(&directory)?;
        fs::copy(source, destination).context("Copy aria2 into the native profile")?;
    }
    Ok(())
}

async fn serve(service: &DownloadService) -> Result<()> {
    let mut output = io::stdout().lock();
    for line in io::stdin().lock().lines() {
        let payload = serde_json::from_str::<Value>(&line?)?;
        let id = payload.get("id").and_then(Value::as_u64);
        let reply = match serde_json::from_value::<Request>(payload) {
            Ok(request) => match dispatch(service, request.command).await {
                Ok(data) => json!({ "id": request.id, "data": data }),
                Err(error) => json!({ "id": request.id, "error": error.to_string() }),
            },
            Err(error) => json!({ "id": id, "error": error.to_string() }),
        };
        serde_json::to_writer(&mut output, &reply)?;
        writeln!(output)?;
        output.flush()?;
    }
    Ok(())
}
