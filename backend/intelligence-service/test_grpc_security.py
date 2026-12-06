import os
import unittest

import grpc_server


class GRPCSecurityPolicyTests(unittest.TestCase):
    def tearDown(self):
        os.environ.pop("ENV", None)
        os.environ.pop("NODE_ENV", None)

    def test_production_environment_is_detected(self):
        os.environ["ENV"] = "production"
        os.environ.pop("NODE_ENV", None)
        self.assertTrue(grpc_server.is_production_environment())

    def test_node_production_environment_is_detected(self):
        os.environ["ENV"] = "development"
        os.environ["NODE_ENV"] = "production"
        self.assertTrue(grpc_server.is_production_environment())

    def test_development_environment_is_not_production(self):
        os.environ["ENV"] = "development"
        os.environ.pop("NODE_ENV", None)
        self.assertFalse(grpc_server.is_production_environment())


if __name__ == "__main__":
    unittest.main()
