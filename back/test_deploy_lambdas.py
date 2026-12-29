import tempfile
import unittest
import json
from pathlib import Path
from unittest.mock import patch

import deploy_lambdas


class VersionedStageTests(unittest.TestCase):
    def test_plan_guard_blocks_business_table_replacement(self) -> None:
        result = type("Result", (), {"stdout": json.dumps({"resource_changes": [{"mode": "managed", "type": "aws_dynamodb_table", "address": "aws_dynamodb_table.tables[users]", "change": {"actions": ["delete", "create"]}}]})})()
        with patch.object(deploy_lambdas.subprocess, "run", return_value=result):
            with self.assertRaises(RuntimeError):
                deploy_lambdas.review_saved_plan("dynamodb", Path("infra"), Path("infra/.deploy.tfplan"), env={}, dry_run=False)

    def test_plan_guard_allows_normal_frontend_asset_rotation(self) -> None:
        result = type("Result", (), {"stdout": json.dumps({"resource_changes": [{"mode": "managed", "type": "aws_s3_object", "address": 'aws_s3_object.site_build_files["old.js"]', "change": {"actions": ["delete"]}}]})})()
        with patch.object(deploy_lambdas.subprocess, "run", return_value=result):
            deploy_lambdas.review_saved_plan("frontend", Path("infra"), Path("infra/.deploy.tfplan"), env={}, dry_run=False)

    def create_stage(
        self,
        directory: Path,
        local_version: str,
        deployed_version: str,
    ) -> deploy_lambdas.VersionedStage:
        local_path = directory / "version_local"
        deployed_path = directory / "version_update"
        local_path.write_text(f"{local_version}\n", encoding="utf-8")
        deployed_path.write_text(f"{deployed_version}\n", encoding="utf-8")
        return deploy_lambdas.load_versioned_stage(
            "test-stage",
            directory,
            directory,
            local_path,
            deployed_path,
        )

    def test_stage_is_pending_when_local_is_greater(self) -> None:
        with tempfile.TemporaryDirectory() as temporary_directory:
            stage = self.create_stage(
                Path(temporary_directory),
                "1.1.0",
                "1.0.9",
            )
            self.assertTrue(deploy_lambdas.is_stage_pending(stage))

    def test_stage_is_not_pending_when_versions_match(self) -> None:
        with tempfile.TemporaryDirectory() as temporary_directory:
            stage = self.create_stage(
                Path(temporary_directory),
                "1.0.0",
                "1.0.0",
            )
            self.assertFalse(deploy_lambdas.is_stage_pending(stage))

    def test_stage_rejects_local_version_lower_than_deployed(self) -> None:
        with tempfile.TemporaryDirectory() as temporary_directory:
            stage = self.create_stage(
                Path(temporary_directory),
                "1.0.0",
                "1.0.1",
            )
            with self.assertRaises(ValueError):
                deploy_lambdas.is_stage_pending(stage)

    def test_dry_run_does_not_update_deployed_version(self) -> None:
        with tempfile.TemporaryDirectory() as temporary_directory:
            directory = Path(temporary_directory)
            stage = self.create_stage(directory, "2.0.0", "1.0.0")
            deploy_lambdas.mark_stage_as_deployed(stage, dry_run=True)
            self.assertEqual(
                stage.deployed_version_path.read_text(encoding="utf-8").strip(),
                "1.0.0",
            )

    def test_success_updates_deployed_version(self) -> None:
        with tempfile.TemporaryDirectory() as temporary_directory:
            directory = Path(temporary_directory)
            stage = self.create_stage(directory, "2.0.0", "1.0.0")
            deploy_lambdas.mark_stage_as_deployed(stage, dry_run=False)
            self.assertEqual(
                stage.deployed_version_path.read_text(encoding="utf-8").strip(),
                "2.0.0",
            )

    def test_resolve_command_finds_npm_executable(self) -> None:
        resolved = deploy_lambdas.resolve_command(["npm", "--version"])
        self.assertTrue(Path(resolved[0]).is_file())
        self.assertEqual(resolved[1:], ["--version"])

    def test_danfe_deploy_republishes_gateway_stage(self) -> None:
        module = deploy_lambdas.LambdaModule("orders_danfe", Path("danfe"), Path("danfe/infra"), "1.0.0", "0.0.0")
        with patch.object(deploy_lambdas, "build_lambda"), patch.object(deploy_lambdas, "deploy_terraform"), \
                patch.object(deploy_lambdas, "mark_as_deployed"), \
                patch.object(deploy_lambdas, "terraform_output", return_value="existing-gateway"), \
                patch.object(deploy_lambdas, "run_command") as run:
            deploy_lambdas.deploy_module(module, env={}, dry_run=True)
            command = run.call_args.args[0]
            self.assertEqual(command[:3], ["aws", "apigateway", "create-deployment"])
            self.assertEqual(command[command.index("--rest-api-id") + 1], "existing-gateway")
            self.assertEqual(command[command.index("--stage-name") + 1], "prod")

    def test_raffle_deploy_republishes_only_existing_rest_gateway(self) -> None:
        module = deploy_lambdas.LambdaModule("sorteios", Path("sorteios"), Path("sorteios/infra"), "1.0.0", "0.0.0")
        with patch.object(deploy_lambdas, "build_lambda"), patch.object(deploy_lambdas, "deploy_terraform"), patch.object(deploy_lambdas, "mark_as_deployed"), patch.object(deploy_lambdas, "terraform_output", return_value="existing-rest"), patch.object(deploy_lambdas, "run_command") as run:
            deploy_lambdas.deploy_module(module, env={}, dry_run=True)
            command = run.call_args.args[0]
            self.assertEqual(command[:3], ["aws", "apigateway", "create-deployment"])
            self.assertIn("existing-rest", command)

    def test_worker_consumes_outputs_and_does_not_republish_rest(self) -> None:
        module = deploy_lambdas.LambdaModule("sorteios_fanout", Path("worker"), Path("worker/infra"), "1.0.0", "0.0.0")
        with patch.object(deploy_lambdas, "build_lambda"), patch.object(deploy_lambdas, "deploy_terraform") as apply, patch.object(deploy_lambdas, "mark_as_deployed"), patch.object(deploy_lambdas, "terraform_output", side_effect=lambda output, *args, **kw: output + "-value"), patch.object(deploy_lambdas, "run_command") as run:
            deploy_lambdas.deploy_module(module, env={"EXISTING": "kept"}, dry_run=True)
            self.assertEqual(apply.call_args.kwargs["env"]["TF_VAR_websocket_api_id"], "websocket_api_id-value")
            self.assertEqual(apply.call_args.kwargs["env"]["EXISTING"], "kept")
            run.assert_not_called()

    def test_shared_domain_forces_worker_rebuild_and_order(self) -> None:
        primary = deploy_lambdas.LambdaModule("sorteios", Path("sorteios"), Path("sorteios/infra"), "1.0.1", "1.0.0")
        worker = deploy_lambdas.LambdaModule("sorteios_fanout", Path("worker"), Path("worker/infra"), "1.0.0", "1.0.0")
        pending = sorted(deploy_lambdas.pending_modules([worker, primary]), key=deploy_lambdas.deployment_order)
        self.assertEqual([module.name for module in pending], ["sorteios", "sorteios_fanout"])

    def test_frontend_waits_for_unselected_dependencies(self) -> None:
        with tempfile.TemporaryDirectory() as temporary_directory:
            root = Path(temporary_directory)
            for name in ("sorteios", "sorteios_fanout"):
                infra = root / name / "infra"
                infra.mkdir(parents=True)
                (infra / "version_local").write_text("1.0.0", encoding="utf-8")
                (infra / "version_update").write_text("0.0.0", encoding="utf-8")
            with patch.object(deploy_lambdas, "BACKEND_DIR", root):
                self.assertFalse(deploy_lambdas.raffle_frontend_dependencies_ready([]))
                modules = [deploy_lambdas.LambdaModule(name, root / name, root / name / "infra", "1.0.0", "0.0.0") for name in ("sorteios", "sorteios_fanout")]
                self.assertTrue(deploy_lambdas.raffle_frontend_dependencies_ready(modules))


if __name__ == "__main__":
    unittest.main()
